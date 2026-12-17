package vm

// SavedFrame is a suspended frame with its stack segment and exception handlers.
type SavedFrame struct {
	// Frame is the suspended frame while Parked. Once resumed it keeps the
	// frame last parked here, which may since run another call, so that
	// parking the same frame again stores no pointer and pays no garbage
	// collector write barrier; only Parked says whether it is suspended.
	Frame *Frame
	// Parked reports whether Frame is suspended in this record.
	Parked bool
	// Stack is the frame's operand stack segment.
	Stack []Slot
	// Handlers is the frame's exception handlers.
	Handlers []Handler
	// Started reports whether the frame has run since it was created.
	Started bool
	// Above holds frames parked together with Frame, relative to its base.
	Above []*Frame
	// Splits records, per generator frame among Above, where its own stack starts.
	Splits [][2]uint32
}
