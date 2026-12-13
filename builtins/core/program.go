package core

// Program describes a compiled program's global references for lazy setup.
type Program struct {
	Globals          []Atom
	NamesConstructor bool
}
