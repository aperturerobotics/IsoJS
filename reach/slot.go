package reach

import "math"

// Slot is a VM stack slot holding raw bits (which may encode a cell index) and its decoded Value.
type Slot struct {
	Raw   uint64
	Value Value
}

// HasCellIndex reports whether the raw slot bits fit in a uint32 cell index.
func (s Slot) HasCellIndex() bool {
	return s.Raw <= math.MaxUint32
}
