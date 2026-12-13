package host

// Closure is a bytecode function: its prototype and captured cells.
type Closure struct {
	// Proto is the function prototype the closure instantiates.
	Proto *FuncProto
	// Upvals are the cell indices of the captured variables.
	Upvals []uint32
	// This is the captured receiver of an arrow function.
	This Value
	// Home is the object a method's super lookups start from.
	Home Value
	// Fields is a class constructor's instance-field initializer.
	Fields Value
}
