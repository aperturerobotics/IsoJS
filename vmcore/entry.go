package vmcore

import (
	"github.com/aperturerobotics/isojs/object"
	"github.com/aperturerobotics/isojs/value"
)

// Entry is one own property's key and value.
type Entry struct {
	Key   object.Atom
	Value value.Value
}
