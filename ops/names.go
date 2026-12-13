package ops

// Names caches the atoms of keys the operations consult by name.
type Names struct {
	// Constructor is the atom of the constructor key.
	Constructor Atom
	// Done is the atom of the done key.
	Done Atom
	// Length is the atom of the length key.
	Length Atom
	// Message is the atom of the message key.
	Message Atom
	// Name is the atom of the name key.
	Name Atom
	// Next is the atom of the next key.
	Next Atom
	// Prototype is the atom of the prototype key.
	Prototype Atom
	// Return is the atom of the return key.
	Return Atom
	// Size is the atom of the size key.
	Size Atom
	// Stack is the atom of the stack key.
	Stack Atom
	// Throw is the atom of the throw key.
	Throw Atom
	// ToString is the atom of the toString key.
	ToString Atom
	// Value is the atom of the value key.
	Value Atom
	// ValueOf is the atom of the valueOf key.
	ValueOf Atom
}
