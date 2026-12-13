package object

// GenState is a generator's state and its saved frame when not done.
type GenState struct {
	Kind  GenStateKind
	Frame *SavedFrame
}
