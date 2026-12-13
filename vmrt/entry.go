package vmrt

import (
	pstr "github.com/aperturerobotics/isojs/strings"
)

// Entry is an own enumerable data property.
type Entry struct {
	// Key is the property key.
	Key pstr.Atom
	// Value is the property value.
	Value Value
}
