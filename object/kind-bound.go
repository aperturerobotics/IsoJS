package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// KindBound is a bound function: target, bound this, and bound arguments.
type KindBound struct {
	// Target is the function that is called.
	Target value.Value
	// This is the bound receiver.
	This value.Value
	// Args holds the bound leading arguments.
	Args []value.Value
}

func (*KindBound) isKind() {}
