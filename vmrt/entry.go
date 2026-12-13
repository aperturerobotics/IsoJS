package vmrt

import (
	pstr "github.com/aperturerobotics/isojs/strings"
)

// Entry is an own enumerable data property.
type Entry struct {
	Key   pstr.Atom
	Value Value
}
