package host

import (
	"math"
)

// CallSite is a bytecode source location: a source tag (ProgramSourceTag for
// the main program, source index + 1 for a loaded module) and a byte offset.
type CallSite struct {
	tag    uint32
	offset uint32
}

// NewCallSite returns the site at offset in source (0 for the main program).
// A source index too large for a tag saturates.
func NewCallSite(offset, source uint32) CallSite {
	tag := uint32(math.MaxUint32)
	if source < math.MaxUint32 {
		tag = source + 1
	}
	return CallSite{tag: tag, offset: offset}
}

// IsProgram reports whether the site is in the main program.
func (c CallSite) IsProgram() bool { return c.tag <= ProgramSourceTag }

// Offset returns the site's byte offset.
func (c CallSite) Offset() uint32 { return c.offset }

// Source returns the site's source index: 0 for the main program, n for the
// nth loaded module.
func (c CallSite) Source() uint32 {
	if c.tag == 0 {
		return 0
	}
	return c.tag - 1
}

// Tag returns the site's source tag.
func (c CallSite) Tag() uint32 {
	if c.tag == 0 {
		return ProgramSourceTag
	}
	return c.tag
}
