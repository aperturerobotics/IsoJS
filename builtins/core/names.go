package core

// Names caches frequently accessed interned property atoms.
type Names struct {
	Length      Atom
	Buffer      Atom
	Prototype   Atom
	Constructor Atom
	Value       Atom
	Done        Atom
	Name        Atom
	Message     Atom
	Description Atom
}
