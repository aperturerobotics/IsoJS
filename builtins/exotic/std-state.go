package exotic

// StdState tracks lazy standard-library initialization flags for a realm.
type StdState struct {
	// Loaded is the set of optional groups already installed.
	Loaded LazyGroup
}
