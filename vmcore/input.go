package vmcore

import (
	"github.com/aperturerobotics/isojs/value"
)

// Input is a native frame step's input.
type Input struct {
	// Kind tells what the step is told: a start, a call's result, a throw, or an
	// early finish.
	Kind InputKind
	// Value is the call's result or the thrown value, as Kind says; it is unused
	// for a start or finish.
	Value value.Value
}
