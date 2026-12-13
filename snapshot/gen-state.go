package snapshot

// GenState holds a generator's suspended frame state.
type GenState struct {
	Frame *SavedFrame
	Done  bool
}
