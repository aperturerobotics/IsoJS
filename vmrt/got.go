package vmrt

// Got is the result of a stepping property read.
type Got struct {
	// Kind says whether the read finished or needs a getter call.
	Kind GotKind
	// Value is the property value when Kind is GotValue.
	Value Value
	// Step requests the getter call when Kind is GotCall.
	Step Step
}
