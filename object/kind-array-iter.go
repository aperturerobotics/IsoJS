package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// KindArrayIter is an iterator over an array.
type KindArrayIter struct {
	// Target is the array being iterated.
	Target value.Id
	// Pos is the index of the next element.
	Pos uint32
	// Kind selects whether it yields keys, values or entries.
	Kind IterKind
}

func (*KindArrayIter) isKind() {}
