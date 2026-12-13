package core

// Names caches frequently accessed interned property atoms.
type Names struct {
	// Length is the atom for "length".
	Length Atom
	// Buffer is the atom for "buffer".
	Buffer Atom
	// Prototype is the atom for "prototype".
	Prototype Atom
	// Constructor is the atom for "constructor".
	Constructor Atom
	// Value is the atom for "value".
	Value Atom
	// Done is the atom for "done".
	Done Atom
	// Name is the atom for "name".
	Name Atom
	// Message is the atom for "message".
	Message Atom
	// Description is the atom for "description".
	Description Atom
}
