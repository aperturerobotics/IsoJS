package builtins

// FrameInput is the event passed into a native frame step.
type FrameInput struct {
	Kind  FrameInputKind
	Value Value
	Err   error
}
