package vmrt

// Step is the outcome of one native frame transition.
type Step struct {
	Kind   StepKind
	Value  Value
	Target int
	Callee Slot
	This   Slot
	Args   []Slot
}
