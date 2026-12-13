package builtins

// StepResult is returned by a resumable native frame step.
type StepResult struct {
	Kind      StepKind
	Value     Value
	Callee    Value
	Args      []Value
	ConvHint  Hint
	ConvValue Value
	IsConvert bool
}
