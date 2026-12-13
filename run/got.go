package run

// Got is the result of a stepping property read (GetStepping): a value, or a getter call to make.
type Got struct {
	// Kind says whether Value or Step holds the result.
	Kind GotKind
	// Value is the value read, used when a value was got.
	Value Value
	// Step is the getter call to make, used when a call is needed.
	Step Step
}
