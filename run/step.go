package run

// Step is the directive returned by a native frame step to the dispatch loop.
type Step struct {
	// Kind says what the dispatch loop does next.
	Kind StepKind
	// Argc is the argument count of a call step.
	Argc int
	// Val is the result of a done step.
	Val Value
}
