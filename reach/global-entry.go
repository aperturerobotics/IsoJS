package reach

// GlobalEntry binds an atom key to a global Value.
type GlobalEntry struct {
	// Key is the name of the global.
	Key Atom
	// Value is the value bound to the global.
	Value Value
}
