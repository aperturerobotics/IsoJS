package run

// Closure is a function made from bytecode.
type Closure struct {
	Proto  *FuncProto
	Upvals []Value
	This   Value
	Home   Value
	Fields Value
}
