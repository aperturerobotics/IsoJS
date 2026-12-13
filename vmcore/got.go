package vmcore

import (
	"github.com/aperturerobotics/isojs/value"
)

// Got is what a native frame's step reads with GetStepping: the value, or,
// when Call is set, the step that calls the program getter it met, whose
// result is the step's next input.
type Got struct {
	// Value is the value read; it is not used when Call is set.
	Value value.Value
	// Call is set when the read met a program getter, and Step calls it.
	Call bool
	// Step is the step that calls the program getter, set with Call.
	Step NativeStep
}
