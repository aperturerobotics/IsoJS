package builtins

// FrameInput is the event passed into a native frame step.
type FrameInput struct {
	// Kind says which event the frame receives.
	Kind FrameInputKind
	// Value is the value a call or conversion returned.
	Value Value
	// Err is the error a call or conversion threw.
	Err error
}
