package host

// SavedCoroutine is the state of a suspended coroutine: its frames and the
// stack slots they own.
type SavedCoroutine struct {
	// Frames are the suspended call frames.
	Frames []Frame
	// Stack is the suspended operand stack.
	Stack []Value
}
