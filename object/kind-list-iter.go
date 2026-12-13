package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// KindListIter is an iterator over a shared list of values.
type KindListIter struct {
	// Items is the list being iterated.
	Items []value.Value
	// Pos is the index of the next element.
	Pos uint32
}

func (*KindListIter) isKind() {}
