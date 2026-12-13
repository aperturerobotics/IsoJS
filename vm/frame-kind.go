package vm

// FrameKind describes what kind of activation a Frame is and its variant payload.
type FrameKind struct {
	Tag FrameKindTag
	// Coroutine is the coroutine index of an async frame.
	Coroutine uint32
	// GenID and Resume describe a generator frame.
	GenID  Id
	Resume Resume
	// NativeOp and Sub identify a native frame's family and step.
	NativeOp uint8
	Sub      uint16
}
