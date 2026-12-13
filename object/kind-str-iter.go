package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// KindStrIter is an iterator over a string.
type KindStrIter struct {
	// S is the string being iterated.
	S value.StrId
	// Pos is the position to continue from.
	Pos uint32
}

func (*KindStrIter) isKind() {}
