package vmrt

import (
	pstr "github.com/aperturerobotics/isojs/strings"
)

// ShownEntry is an own enumerable property as shown by console formatting.
// Accessor properties carry a Label such as "[Getter]" instead of a value.
type ShownEntry struct {
	// Key is the property key.
	Key pstr.Atom
	// Value is the property value.
	Value Value
	// IsAccessor reports whether the property is an accessor.
	IsAccessor bool
	// Label is the label shown in place of an accessor's value.
	Label string
}
