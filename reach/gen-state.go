package reach

// GenState holds the execution state of a generator or async generator.
type GenState struct {
	Kind  GenStateKind
	Saved *SavedFrame
}
