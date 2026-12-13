package vmrt

import (
	pstr "github.com/aperturerobotics/isojs/strings"
)

// Property stores one own property on an Obj.
type Property struct {
	// Key is the property key.
	Key pstr.Atom
	// Value is the value of a data property.
	Value Value
	// Getter is the getter of an accessor property.
	Getter Value
	// Setter is the setter of an accessor property.
	Setter Value
	// Flags holds the property flags.
	Flags uint8
}
