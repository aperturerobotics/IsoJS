package reach

// SavedFrame stores a suspended coroutine or generator execution state.
type SavedFrame struct {
	// Frame is the frame the execution suspended in, or nil when there is none.
	Frame *Frame
	// Above is the frames that sat above Frame.
	Above []Frame
	// Stack is the stack slots saved with the execution.
	Stack []Slot
}
