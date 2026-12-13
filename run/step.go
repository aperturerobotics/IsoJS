package run

// Step is the directive returned by a native frame step to the dispatch loop.
type Step struct {
	Kind StepKind
	Argc int
	Val  Value
}
