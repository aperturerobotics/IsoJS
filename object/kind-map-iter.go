package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// KindMapIter is an iterator over a Map or Set; Pos is the logical position to continue from, math.MaxUint64 once done.
type KindMapIter struct {
	// Target is the Map or Set being iterated.
	Target value.Id
	// Pos is the logical position to continue from.
	Pos uint64
	// Kind selects whether it yields keys, values or entries.
	Kind IterKind
}

func (*KindMapIter) isKind() {}
