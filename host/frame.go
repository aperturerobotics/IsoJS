package host

// Frame is one active call on the VM call stack.
type Frame struct {
	Kind  FrameKind
	Proto *FuncProto
	// Callee is the called function object, or NoID.
	Callee ID
	PC     uint32
	// Base is the frame's first stack slot.
	Base uint32
	This Value
	// Site is where the frame was called from, when HasSite.
	Site    CallSite
	HasSite bool
	// Name labels a native or host frame in stack traces.
	Name string
	// Coroutine is the coroutine a FrameAsync frame runs.
	Coroutine uint32
}
