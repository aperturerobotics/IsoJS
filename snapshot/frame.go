package snapshot

// Frame represents an active call frame on the VM call stack.
type Frame struct {
	Func   *FuncProto
	PC     uint32
	Base   uint32
	Upvals []uint32
	This   Value
	Site   *CallSite
}
