package vmcore

import (
	"github.com/aperturerobotics/isojs/value"
)

// NativeStep is a native frame step's outcome.
type NativeStep struct {
	// Kind tells whether the step finishes the frame or makes a call.
	Kind NativeStepKind
	// Value is the value a StepDone finishes the frame with.
	Value value.Value
	// Argc is the number of arguments of the call a StepCall makes.
	Argc int
}
