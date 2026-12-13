package builtins

// StepResult is returned by a resumable native frame step.
type StepResult struct {
	// Kind says whether the frame is done or needs a call.
	Kind StepKind
	// Value is the final value, when the step is done.
	Value Value
	// Callee is the function to call.
	Callee Value
	// Args holds the arguments of the call.
	Args []Value
	// ConvHint is the hint for a conversion request.
	ConvHint Hint
	// ConvValue is the value to convert when IsConvert is set.
	ConvValue Value
	// IsConvert marks a request to convert ConvValue to a primitive, not to call
	// Callee.
	IsConvert bool
}
