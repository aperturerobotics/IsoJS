package snapshot

// Frame represents an active call frame on the VM call stack.
type Frame struct {
	// Func is the function being executed.
	Func *FuncProto
	// PC is the index of the next instruction.
	PC uint32
	// Base is the stack index of the frame's first slot.
	Base uint32
	// Upvals are the cell indices of the captured variables.
	Upvals []uint32
	// This is the receiver of the call.
	This Value
	// Site records the call site for stack traces.
	Site *CallSite
}
