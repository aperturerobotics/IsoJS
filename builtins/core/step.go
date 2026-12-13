package core

// Step represents the outcome of a frame conversion step.
type Step struct {
	// Done reports whether the conversion step has finished.
	Done bool
	// Value is the step's result value.
	Value Value
}
