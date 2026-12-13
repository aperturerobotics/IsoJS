package reach

// GenState holds the execution state of a generator or async generator.
type GenState struct {
	// Kind is the generator's lifecycle state.
	Kind GenStateKind
	// Saved is the suspended execution, kept while the generator is suspended or
	// running.
	Saved *SavedFrame
}
