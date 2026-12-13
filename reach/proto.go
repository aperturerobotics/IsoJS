package reach

// Proto represents a compiled function prototype's metadata and referenced atoms.
type Proto struct {
	HasPositions bool
	Source       uint32
	Atoms        []Atom
}
