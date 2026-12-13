package snapshot

// GenState holds a generator's suspended frame state.
type GenState struct {
	// Frame is the suspended generator frame.
	Frame *SavedFrame
	// Done reports that the generator has finished.
	Done bool
}
