package conversion

import "github.com/aperturerobotics/isojs/vm"

// Step is the outcome of a frame-level conversion.
type Step struct {
	Kind   StepKind
	Result vm.Value
}
