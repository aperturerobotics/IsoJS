package vm

// Frame is one activation record on the VM call stack.
type Frame struct {
	Func   *FuncProto
	PC     int
	Base   int
	Upvals []uint32
	// HBase is where this frame's exception handlers start in the handler stack.
	HBase uint32
	// Extra holds arguments beyond the declared parameters, for rest parameters and arguments.
	Extra []Value
	Argc  uint32
	Kind  FrameKind
	// IsBase marks a frame whose completion returns from Run rather than to a caller frame.
	IsBase bool
	// Pinned marks a reusable callback frame owned by a CallbackRunner (not returned to spareFrames).
	Pinned bool
	// YieldPC is where a generator frame last yielded, or NoYield.
	YieldPC uint32
	// Depth counts the frames toward the call-stack limit up to and including this one.
	Depth uint32
}
