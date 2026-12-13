package replay

import (
	"fmt"
	"sort"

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

// CheckOp is the decoded summary of a batch op that Checks needs for resource
// accounting and handle liveness validation.
type CheckOp struct {
	Op      string
	Key     string
	Handle  uint32
	Size    uint64
	Targets []string // canvas keys rendered into by the op
}

// Checks validates batches against host resource limits and handle liveness.
type Checks struct {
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
	// Collect sorted unique canvas keys targeted by render passes.
	*dst = (*dst)[:0]
	seen := make(map[string]struct{})
	for _, op := range ops {
		for _, k := range op.Targets {
			if _, ok := seen[k]; !ok {
				seen[k] = struct{}{}
				*dst = append(*dst, k)
			}
		}
		if op.Op == "beginRenderPass" && op.Key != "" {
			if _, ok := seen[op.Key]; !ok {
				seen[op.Key] = struct{}{}
				*dst = append(*dst, op.Key)
			}
		}
	}
	sort.Strings(*dst)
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
					message: fmt.Sprintf("buffer size %d exceeds limit %d", op.Size, gpu.MaxBufferSize),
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
					message: fmt.Sprintf("unknown canvas %q", op.Key),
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
						message: fmt.Sprintf("no handle %d", op.Handle),
						count:   i,
					}
				}
			}
		}
	}
	_ = byteLen
	return nil
}
