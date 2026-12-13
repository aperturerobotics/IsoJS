package vm

// GenState holds the execution state of a synchronous generator.
type GenState struct {
	// Status is the generator's lifecycle state.
	Status GenStatus
	// Saved is the suspended frame, or nil when the generator is running or done.
	Saved *SavedFrame
}
