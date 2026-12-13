package vm

// GenState holds the execution state of a synchronous generator.
type GenState struct {
	Status GenStatus
	Saved  *SavedFrame
}
