package vmrt

import (
	pstr "github.com/aperturerobotics/isojs/strings"
)

// Property stores one own property on an Obj.
type Property struct {
	Key    pstr.Atom
	Value  Value
	Getter Value
	Setter Value
	Flags  uint8
}
