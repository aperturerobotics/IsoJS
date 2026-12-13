package snapshot

// SavedFrame represents a suspended generator or coroutine frame.
type SavedFrame struct {
	Frame *Frame
	Stack []Value
}
