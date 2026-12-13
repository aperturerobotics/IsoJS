package exotic

// Realm holds per-realm standard-library state.
type Realm struct {
	// Std holds the lazily installed standard-library groups.
	Std StdState
}
