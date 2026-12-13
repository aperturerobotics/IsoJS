package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// KindHostItems is an object whose keys missing from it and its prototypes are the host's; Hooks are get, set, and delete.
type KindHostItems struct {
	// Hooks holds the get, set and delete functions.
	Hooks [3]value.Value
}

func (*KindHostItems) isKind() {}
