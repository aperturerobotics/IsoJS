package vmcore

import (
	"github.com/aperturerobotics/isojs/value"
)

// Visit is one visit(holder, key, depth) of the walk.
type Visit struct {
	// Holder is the object whose key the visit reads.
	Holder value.Value
	// Key is the key the visit reads.
	Key value.Value
	// Depth is the visit's nesting depth.
	Depth uint32
	// Step is where the visit is in its container.
	Step Step
}
