package bytecode

// CalleeInfo records the source name of a call site at a bytecode offset.
type CalleeInfo struct {
	// PC is the code offset of the call.
	PC uint32
	// Name is the source name of the callee.
	Name string
}
