package run

// Names holds the atoms of property keys the VM reads by name.
type Names struct {
	// Name is the atom of "name".
	Name Atom
	// Message is the atom of "message".
	Message Atom
	// Stack is the atom of "stack".
	Stack Atom
	// Prototype is the atom of "prototype".
	Prototype Atom
	// Constructor is the atom of "constructor".
	Constructor Atom
	// Length is the atom of "length".
	Length Atom
	// Next is the atom of "next".
	Next Atom
	// Return is the atom of "return".
	Return Atom
	// Done is the atom of "done".
	Done Atom
	// Value is the atom of "value".
	Value Atom
}
