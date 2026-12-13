package vmcore

import (
	"github.com/aperturerobotics/isojs/value"
)

// Visit is one visit(holder, key, depth) of the walk.
type Visit struct {
	Holder value.Value
	Key    value.Value
	Depth  uint32
	Step   Step
}
