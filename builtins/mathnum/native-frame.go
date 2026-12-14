package builtins

// NativeFrame stores the slot state of an active resumable native operation.
type NativeFrame struct {
	// Op is the operation the frame runs.
	Op NativeOp
	// Sub selects a sub-operation of the callbacks operation.
	Sub int
	// Callee is the heap id of the function being run.
	Callee ObjectID
	// This is the this value of the call.
	This Value
	// Slots holds the frame's slots, which the operation assigns meanings to.
	Slots []Value
}
