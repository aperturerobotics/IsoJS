package reach

// SavedFrame stores a suspended coroutine or generator execution state.
type SavedFrame struct {
	Frame *Frame
	Above []Frame
	Stack []Slot
}
