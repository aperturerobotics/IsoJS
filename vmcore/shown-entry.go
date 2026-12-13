package vmcore

import (
	"github.com/aperturerobotics/isojs/object"
	"github.com/aperturerobotics/isojs/value"
)

// ShownEntry is an own property as display shows it: its value, or for a
// program accessor its Label instead.
type ShownEntry struct {
	Key   object.Atom
	Value value.Value
	// Label is set, in place of Value, for a program accessor.
	Label string
}
