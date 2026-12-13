package run

// NativeFrame records a native frame on the stack: the step it runs (Op and family member Sub) and where its
// slots start (Base); the callee and receiver sit in the two slots below Base.
type NativeFrame struct {
	Op   NativeOp
	Sub  uint16
	Base int
}
