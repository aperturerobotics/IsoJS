package vmcore

import (
	"github.com/aperturerobotics/isojs/object"
	"github.com/aperturerobotics/isojs/value"
)

// ShownEntry is an own property as display shows it: its value, or for a
// program accessor its Label instead.
type ShownEntry struct {
	// Key is the property's key.
	Key object.Atom
	// Value is the property's value, or undefined for a program accessor.
	Value value.Value
	// Label is set, in place of Value, for a program accessor.
	Label string
}
