package vmrt

import (
	pstr "github.com/aperturerobotics/isojs/strings"
)

// ShownEntry is an own enumerable property as shown by console formatting.
// Accessor properties carry a Label such as "[Getter]" instead of a value.
type ShownEntry struct {
	Key        pstr.Atom
	Value      Value
	IsAccessor bool
	Label      string
}
