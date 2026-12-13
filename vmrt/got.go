package vmrt

// Got is the result of a stepping property read.
type Got struct {
	Kind  GotKind
	Value Value
	Step  Step
}
