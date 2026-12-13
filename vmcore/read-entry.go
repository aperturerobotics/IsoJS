package vmcore

import (
	"github.com/aperturerobotics/isojs/object"
	"github.com/aperturerobotics/isojs/value"
)

// ReadEntry is a program getter's value read ahead for a built-in.
type ReadEntry struct {
	Receiver value.Value
	Key      object.Atom
	Value    value.Value
}
