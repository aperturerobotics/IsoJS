package vmrt

// NativeFrame is one activation of a native state machine. Its slots live on
// vm.Stack starting at Base.
type NativeFrame struct {
	Op       NativeOp
	Sub      uint16
	Base     int
	Callee   Slot
	This     Slot
	Handlers []Handler
}
