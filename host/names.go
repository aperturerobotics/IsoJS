package host

// Names caches atoms the VM uses often.
type Names struct {
	// Length is the atom for "length".
	Length Atom
	// Name is the atom for "name".
	Name Atom
	// Message is the atom for "message".
	Message Atom
	// Stack is the atom for "stack".
	Stack Atom
	// Prototype is the atom for "prototype".
	Prototype Atom
	// Constructor is the atom for "constructor".
	Constructor Atom
	// Then is the atom for "then".
	Then Atom
}
