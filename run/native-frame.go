package run

// NativeFrame records a native frame on the stack: the step it runs (Op and family member Sub) and where its
// slots start (Base); the callee and receiver sit in the two slots below Base.
type NativeFrame struct {
	// Op is the step family the frame runs.
	Op NativeOp
	// Sub is the family member within Op.
	Sub uint16
	// Base is the stack index where the frame's slots start.
	Base int
}
