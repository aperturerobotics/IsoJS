package host

// Frame is one active call on the VM call stack.
type Frame struct {
	// Kind selects how the frame runs.
	Kind FrameKind
	// Proto is the function being run.
	Proto *FuncProto
	// Callee is the called function object, or NoID.
	Callee ID
	// PC is the index of the next instruction.
	PC uint32
	// Base is the frame's first stack slot.
	Base uint32
	// This is the receiver of the call.
	This Value
	// Site is where the frame was called from, when HasSite.
	Site CallSite
	// HasSite reports that Site is set.
	HasSite bool
	// Name labels a native or host frame in stack traces.
	Name string
	// Coroutine is the coroutine a FrameAsync frame runs.
	Coroutine uint32
}
