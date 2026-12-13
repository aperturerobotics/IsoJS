package vmrt

import (
	pstr "github.com/aperturerobotics/isojs/strings"
)

// Names caches atoms for property keys the runtime reads frequently.
type Names struct {
	Name    pstr.Atom
	Message pstr.Atom
	ToJSON  pstr.Atom
	Done    pstr.Atom
	Value   pstr.Atom
	Next    pstr.Atom
	Return  pstr.Atom
	Throw   pstr.Atom
}
