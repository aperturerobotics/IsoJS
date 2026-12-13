package hostfunc

import (
	"fmt"
	"sync/atomic"
)

// Call carries metadata for an invocation of a host function.
type Call struct {
	runID      string
	callID     uint64
	suspending *atomic.Bool
	site       *callSite
	raw        []HostString
}

// NewCall constructs a Call for runID and callID.
func NewCall(runID string, callID uint64, suspending *atomic.Bool) *Call {
	return &Call{
		runID:      runID,
		callID:     callID,
		suspending: suspending,
	}
}

// WithSite attaches source location metadata to the Call.
func (c *Call) WithSite(offset, lineOffset uint32, code string) *Call {
	cp := *c
	cp.site = &callSite{offset: offset, lineOffset: lineOffset, code: code}
	return &cp
}

// WithRawStrings attaches tagged-template raw strings to the Call.
func (c *Call) WithRawStrings(raw []HostString) *Call {
	// Copy the caller slice so the Call owns its raw template strings.
	cp := *c
	if raw != nil {
		cp.raw = make([]HostString, len(raw))
		copy(cp.raw, raw)
	} else {
		cp.raw = nil
	}
	return &cp
}

// RawStrings returns a copy of the tagged template raw strings, if any.
func (c *Call) RawStrings() ([]HostString, bool) {
	// Return a defensive copy so callers cannot mutate Call state.
	if c == nil || c.raw == nil {
		return nil, false
	}
	out := make([]HostString, len(c.raw))
	copy(out, c.raw)
	return out, true
}

// Location returns the 1-based line and column of the call site in the source.
func (c *Call) Location() (line, col uint32, ok bool) {
	// Clamp offset to source length and scan newlines to compute 1-based line and column.
	if c == nil || c.site == nil {
		return 0, 0, false
	}
	code := c.site.code
	off := int(c.site.offset)
	if off > len(code) {
		off = len(code)
	}
	line = 1 + c.site.lineOffset
	col = 1
	for i := 0; i < off; i++ {
		if code[i] == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return line, col, true
}

// Key returns the call stable identifier "<runId>:<callId>".
func (c *Call) Key() string {
	return fmt.Sprintf("%s:%d", c.runID, c.callID)
}

// Suspending reports whether the run is currently suspending.
func (c *Call) Suspending() bool {
	if c == nil || c.suspending == nil {
		return false
	}
	return c.suspending.Load()
}

// String implements fmt.Stringer.
func (c *Call) String() string {
	return fmt.Sprintf("Call(%s)", c.Key())
}
