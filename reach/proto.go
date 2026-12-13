package reach

// Proto represents a compiled function prototype's metadata and referenced atoms.
type Proto struct {
	// HasPositions is set when the function records source positions.
	HasPositions bool
	// Source is the id of the source the positions refer to, or zero when there
	// is none.
	Source uint32
	// Atoms is the names the function refers to.
	Atoms []Atom
}
