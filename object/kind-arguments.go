package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// KindArguments is an arguments object's elements.
type KindArguments struct {
	// Items holds the elements in index order.
	Items []value.Value
}

func (*KindArguments) isKind() {}
