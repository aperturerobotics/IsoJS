package vm

// Frame is one activation record on the VM call stack.
type Frame struct {
	// Func is the function prototype being run.
	Func *FuncProto
	// PC is the index of the next instruction in the function's code.
	PC int
	// Base is the operand stack index where the frame's locals start.
	Base int
	// Upvals is the cell indexes of the frame's captured variables.
	Upvals []uint32
	// HBase is where this frame's exception handlers start in the handler stack.
	HBase uint32
	// Extra holds arguments beyond the declared parameters, for rest parameters and arguments.
	Extra []Value
	// Argc is the number of arguments the call passed.
	Argc uint32
	// Kind is the frame's kind.
	Kind FrameKind
	// IsBase marks a frame whose completion returns from Run rather than to a caller frame.
	IsBase bool
	// Pinned marks a callback frame a CallbackRunner holds, which a pop leaves to the runner's Release.
	Pinned bool
	// YieldPC is where a generator frame last yielded, or NoYield.
	YieldPC uint32
	// Depth counts the frames toward the call-stack limit up to and including this one.
	Depth uint32
}
