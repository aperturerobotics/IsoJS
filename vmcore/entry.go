package vmcore

import (
	"github.com/aperturerobotics/isojs/object"
	"github.com/aperturerobotics/isojs/value"
)

// Entry is one own property's key and value.
type Entry struct {
	// Key is the property's key.
	Key object.Atom
	// Value is the property's value.
	Value value.Value
}
