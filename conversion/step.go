package conversion

import "github.com/aperturerobotics/isojs/vm"

// Step is the outcome of a frame-level conversion.
type Step struct {
	// Kind says how the conversion step ended.
	Kind StepKind
	// Result is the converted value when the step is done.
	Result vm.Value
}
