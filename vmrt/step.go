package vmrt

// Step is the outcome of one native frame transition.
type Step struct {
	// Kind says what the frame does next.
	Kind StepKind
	// Value is the produced value for StepDone.
	Value Value
	// Target is the code position the caller continues at for StepJump.
	Target int
	// Callee is the function to call for StepCall and StepCallUncounted.
	Callee Slot
	// This is the receiver of the call.
	This Slot
	// Args holds the arguments of the call.
	Args []Slot
}
