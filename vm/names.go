package vm

// Names holds the atoms of property names the VM uses directly.
type Names struct {
	// Length is the atom for "length".
	Length Atom
	// Name is the atom for "name".
	Name Atom
	// Prototype is the atom for "prototype".
	Prototype Atom
	// Constructor is the atom for "constructor".
	Constructor Atom
	// Message is the atom for "message".
	Message Atom
	// Next is the atom for "next".
	Next Atom
	// Done is the atom for "done".
	Done Atom
	// Value is the atom for "value".
	Value Atom
	// Then is the atom for "then".
	Then Atom
	// ToString is the atom for "toString".
	ToString Atom
	// ValueOf is the atom for "valueOf".
	ValueOf Atom
	// Join is the atom for "join".
	Join Atom
	// ToJSON is the atom for "toJSON".
	ToJSON Atom
	// Size is the atom for "size".
	Size Atom
	// Return is the atom for "return".
	Return Atom
	// Cause is the atom for "cause".
	Cause Atom
	// Stack is the atom for "stack".
	Stack Atom
	// Status is the atom for "status".
	Status Atom
	// Reason is the atom for "reason".
	Reason Atom
	// Errors is the atom for "errors".
	Errors Atom
	// ByteLength is the atom for "byteLength".
	ByteLength Atom
	// ByteOffset is the atom for "byteOffset".
	ByteOffset Atom
	// Buffer is the atom for "buffer".
	Buffer Atom
	// Index is the atom for "index".
	Index Atom
	// Input is the atom for "input".
	Input Atom
	// Groups is the atom for "groups".
	Groups Atom
	// Indices is the atom for "indices".
	Indices Atom
	// Enumerable is the atom for "enumerable".
	Enumerable Atom
	// Configurable is the atom for "configurable".
	Configurable Atom
	// Writable is the atom for "writable".
	Writable Atom
	// Get is the atom for "get".
	Get Atom
	// Set is the atom for "set".
	Set Atom
}
