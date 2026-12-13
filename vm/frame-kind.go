package vm

// FrameKind describes what kind of activation a Frame is and its variant payload.
type FrameKind struct {
	// Tag selects which of the other fields apply.
	Tag FrameKindTag
	// Coroutine is the coroutine index of an async frame.
	Coroutine uint32
	// GenID is the generator a generator frame runs.
	GenID Id
	// Resume says how a generator frame hands its yields back.
	Resume Resume
	// NativeOp identifies a native frame's family.
	NativeOp uint8
	// Sub identifies a native frame's step.
	Sub uint16
}
