package host

// SavedCoroutine is the state of a suspended coroutine: its frames and the
// stack slots they own.
type SavedCoroutine struct {
	Frames []Frame
	Stack  []Value
}
