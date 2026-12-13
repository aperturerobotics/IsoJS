package snapshot

// SavedFrame represents a suspended generator or coroutine frame.
type SavedFrame struct {
	// Frame is the suspended frame.
	Frame *Frame
	// Stack is the frame's operand stack.
	Stack []Value
}
