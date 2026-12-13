package snapshot

// Closure holds a function prototype and captured upvalues.
type Closure struct {
	Proto  *FuncProto
	Upvals []uint32
	This   Value
	Home   Value
	Fields Value
}
