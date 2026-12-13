package vm

// SavedFrame is a suspended frame with its stack segment and exception handlers.
type SavedFrame struct {
	Frame    *Frame
	Stack    []Slot
	Handlers []Handler
	Started  bool
	// Above holds frames parked together with Frame, relative to its base.
	Above []*Frame
	// Splits records, per generator frame among Above, where its own stack starts.
	Splits [][2]uint32
}
