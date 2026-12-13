package object

// GenState is a generator's state and its saved frame when not done.
type GenState struct {
	// Kind is whether the generator is suspended, running or done.
	Kind GenStateKind
	// Frame is the saved frame, or nil once done.
	Frame *SavedFrame
}
