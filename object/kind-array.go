package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// KindArray is an array's dense elements.
type KindArray struct {
	// Items holds the elements in index order.
	Items []value.Value
}

func (*KindArray) isKind() {}
