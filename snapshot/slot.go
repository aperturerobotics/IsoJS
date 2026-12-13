package snapshot

// Slot holds a mutable VM value cell (e.g. upvalue cell or stack entry).
type Slot struct {
	// Val is the cell value.
	Val Value
}

// Get returns the value stored in the slot.
func (s Slot) Get() Value { return s.Val }

// Set updates the value stored in the slot.
func (s *Slot) Set(v Value) { s.Val = v }
