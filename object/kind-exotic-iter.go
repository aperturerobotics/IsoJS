package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// KindExoticIter is a live iterator over a standard-library collection.
type KindExoticIter struct {
	// Target is the collection being iterated.
	Target value.Id
	// Pos is the position to continue from.
	Pos uint32
	// Kind selects whether it yields keys, values or entries.
	Kind IterKind
}

func (*KindExoticIter) isKind() {}
