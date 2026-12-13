package vmrt

import (
	pstr "github.com/aperturerobotics/isojs/strings"
)

// Names caches atoms for property keys the runtime reads frequently.
type Names struct {
	// Name is the atom of "name".
	Name pstr.Atom
	// Message is the atom of "message".
	Message pstr.Atom
	// ToJSON is the atom of "toJSON".
	ToJSON pstr.Atom
	// Done is the atom of "done".
	Done pstr.Atom
	// Value is the atom of "value".
	Value pstr.Atom
	// Next is the atom of "next".
	Next pstr.Atom
	// Return is the atom of "return".
	Return pstr.Atom
	// Throw is the atom of "throw".
	Throw pstr.Atom
}
