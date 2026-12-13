package run

// Got is the result of a stepping property read (GetStepping): a value, or a getter call to make.
type Got struct {
	Kind  GotKind
	Value Value
	Step  Step
}
