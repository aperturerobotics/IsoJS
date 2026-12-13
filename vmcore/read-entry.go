package vmcore

import (
	"github.com/aperturerobotics/isojs/object"
	"github.com/aperturerobotics/isojs/value"
)

// ReadEntry is a program getter's value read ahead for a built-in.
type ReadEntry struct {
	// Receiver is the value the getter was read from.
	Receiver value.Value
	// Key is the key of the getter.
	Key object.Atom
	// Value is the value the getter gave.
	Value value.Value
}
