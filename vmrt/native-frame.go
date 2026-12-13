package vmrt

// NativeFrame is one activation of a native state machine. Its slots live on
// vm.Stack starting at Base.
type NativeFrame struct {
	// Op identifies the subsystem that owns the frame.
	Op NativeOp
	// Sub is the state machine position within Op.
	Sub uint16
	// Base is the stack index of the frame's first slot.
	Base int
	// Callee is the function the frame was entered with.
	Callee Slot
	// This is the receiver the frame was entered with.
	This Slot
	// Handlers lists the catch targets registered by the frame.
	Handlers []Handler
}
