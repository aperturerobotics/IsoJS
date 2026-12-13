package vm

// ClosureData holds the function prototype and captured cell indices of a closure.
type ClosureData struct {
	Proto  *FuncProto
	Upvals []uint32
	Home   Id
	// This is the this value of the frame that created an arrow, which
	// every call of the arrow receives in place of its receiver; it is
	// unused for other functions.
	This Value
}
