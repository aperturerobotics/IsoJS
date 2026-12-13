package vmcore

import (
	"github.com/aperturerobotics/isojs/value"
)

// Got is what a native frame's step reads with GetStepping: the value, or,
// when Call is set, the step that calls the program getter it met, whose
// result is the step's next input.
type Got struct {
	Value value.Value
	Call  bool
	Step  NativeStep
}
