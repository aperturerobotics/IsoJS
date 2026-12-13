package vmcore

import (
	"github.com/aperturerobotics/isojs/object"
)

// Names holds atoms the core uses often.
type Names struct {
	// Message is the atom of the message key.
	Message object.Atom
	// Name is the atom of the name key.
	Name object.Atom
	// Stack is the atom of the stack key.
	Stack object.Atom
	// Then is the atom of the then key.
	Then object.Atom
	// ToJSON is the atom of the toJSON key.
	ToJSON object.Atom
	// Value is the atom of the value key.
	Value object.Atom
	// Done is the atom of the done key.
	Done object.Atom
	// Next is the atom of the next key.
	Next object.Atom
	// Return is the atom of the return key.
	Return object.Atom
	// Throw is the atom of the throw key.
	Throw object.Atom
	// Size is the atom of the size key.
	Size object.Atom
	// Length is the atom of the length key.
	Length object.Atom
	// Description is the atom of the description key.
	Description object.Atom
	// Get is the atom of the get key.
	Get object.Atom
	// Set is the atom of the set key.
	Set object.Atom
	// Writable is the atom of the writable key.
	Writable object.Atom
	// Enumerable is the atom of the enumerable key.
	Enumerable object.Atom
	// Configurable is the atom of the configurable key.
	Configurable object.Atom
	// Proto is the atom of the __proto__ key.
	Proto object.Atom
	// Constructor is the atom of the constructor key.
	Constructor object.Atom
	// Prototype is the atom of the prototype key.
	Prototype object.Atom
	// Status is the atom of the status key.
	Status object.Atom
	// Reason is the atom of the reason key.
	Reason object.Atom
	// AsyncIterator is the atom of the Symbol.asyncIterator well-known symbol.
	AsyncIterator object.Atom
	// Iterator is the atom of the Symbol.iterator well-known symbol.
	Iterator object.Atom
}
