package replay

import (
	"slices"
	"strconv"

	"github.com/aperturerobotics/isojs/gpu"
)

type checkFailureKind uint8

const (
	checkFailMessage checkFailureKind = iota
	checkFailStale
)

type checkFailure struct {
	kind    checkFailureKind
	message string
	// count is the number of valid prefix ops before the failure (-1 if whole batch rejected).
	count int
}

// Checks validates batches against host resource limits and handle liveness.
type Checks struct {
	// Resources is the total byte size of the live resources.
	Resources    uint64
	lastHandle   uint64
	lostUpTo     uint64
	handles      map[uint32]uint64 // handle -> resource byte size
	frameDraws   uint32
	maxFrameDraw uint32
}

// NewChecks initializes a Checks state with default host limits.
func NewChecks() Checks {
	return Checks{
		handles:      make(map[uint32]uint64),
		maxFrameDraw: 10_000,
	}
}

// Last returns the greatest handle created so far.
func (c *Checks) Last() uint64 {
	return c.lastHandle
}

// Made records that handles up to last were previously created (e.g. before a snapshot restore).
func (c *Checks) Made(last uint64) {
	if last > c.lastHandle {
		c.lastHandle = last
	}
}

// Lost marks all currently allocated handles as lost after a device loss or snapshot restore.
func (c *Checks) Lost() {
	if c.lastHandle > c.lostUpTo {
		c.lostUpTo = c.lastHandle
	}
	clear(c.handles)
	c.Resources = 0
}

// EndFrame resets per-frame counters.
func (c *Checks) EndFrame() {
	c.frameDraws = 0
}

// RenderedInto collects the distinct canvas keys that ops render into, reusing dst.
func (c *Checks) RenderedInto(ops []CheckOp, dst *[]string) {
	// Collect sorted unique canvas keys targeted by render passes, using linear
	// dedup for small canvas counts before switching to a map.
	out := (*dst)[:0]
	var seen map[string]struct{}
	add := func(k string) {
		if seen != nil {
			if _, ok := seen[k]; ok {
				return
			}
			seen[k] = struct{}{}
			out = append(out, k)
			return
		}
		if slices.Contains(out, k) {
			return
		}
		out = append(out, k)
		if len(out) >= 8 {
			seen = make(map[string]struct{}, 16)
			for _, existing := range out {
				seen[existing] = struct{}{}
			}
		}
	}
	for i := range ops {
		op := &ops[i]
		for _, k := range op.Targets {
			add(k)
		}
		if op.Op == "beginRenderPass" && op.Key != "" {
			add(op.Key)
		}
	}
	if len(out) > 1 {
		slices.Sort(out)
	}
	*dst = out
}

// Rendered returns the sorted distinct canvas keys rendered into by ops.
func (c *Checks) Rendered(ops []CheckOp) []string {
	var keys []string
	c.RenderedInto(ops, &keys)
	return keys
}

// Batch validates a batch of ops and returns nil or a checkFailure.
func (c *Checks) Batch(ops []CheckOp, byteLen int, canvasPresent func(string) bool) *checkFailure {
	for i, op := range ops {
		switch op.Op {
		case "createBuffer", "createTexture", "createShaderModule", "createPipeline", "createBindGroup", "createSampler", "createView":
			if op.Op == "createBuffer" && op.Size > gpu.MaxBufferSize {
				return &checkFailure{
					kind:    checkFailMessage,
					message: "buffer size " + strconv.FormatUint(op.Size, 10) + " exceeds limit " + strconv.FormatUint(gpu.MaxBufferSize, 10),
					count:   i,
				}
			}
			if op.Handle > 0 {
				if uint64(op.Handle) > c.lastHandle {
					c.lastHandle = uint64(op.Handle)
				}
				c.handles[op.Handle] = op.Size
				c.Resources += op.Size
			}
		case "destroy":
			if sz, ok := c.handles[op.Handle]; ok {
				delete(c.handles, op.Handle)
				if c.Resources >= sz {
					c.Resources -= sz
				} else {
					c.Resources = 0
				}
			} else if op.Handle > 0 && uint64(op.Handle) <= c.lostUpTo {
				return &checkFailure{kind: checkFailStale, count: -1}
			}
		case "context":
			if op.Key != "" && !canvasPresent(op.Key) {
				return &checkFailure{
					kind:    checkFailMessage,
					message: "unknown canvas " + strconv.Quote(op.Key),
					count:   i,
				}
			}
		case "useHandle", "writeBuffer", "beginRenderPass", "setPipeline", "setBindGroup":
			if op.Handle > 0 {
				if _, ok := c.handles[op.Handle]; !ok {
					if uint64(op.Handle) <= c.lostUpTo {
						return &checkFailure{kind: checkFailStale, count: -1}
					}
					return &checkFailure{
						kind:    checkFailMessage,
						message: "no handle " + strconv.FormatUint(uint64(op.Handle), 10),
						count:   i,
					}
				}
			}
		}
	}
	_ = byteLen
	return nil
}
