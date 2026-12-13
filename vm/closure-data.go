package vm

// ClosureData holds the function prototype and captured cell indices of a closure.
type ClosureData struct {
	Proto  *FuncProto
	Upvals []uint32
	Home   Id
}
