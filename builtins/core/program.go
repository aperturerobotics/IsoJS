package core

// Program describes a compiled program's global references for lazy setup.
type Program struct {
	// Globals lists the global names the program references.
	Globals []Atom
	// NamesConstructor reports whether the program references the name
	// "constructor".
	NamesConstructor bool
}
