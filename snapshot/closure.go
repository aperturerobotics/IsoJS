package snapshot

// Closure holds a function prototype and captured upvalues.
type Closure struct {
	// Proto is the function prototype the closure instantiates.
	Proto *FuncProto
	// Upvals are the cell indices of the captured variables.
	Upvals []uint32
	// This is the lexical this of an arrow function.
	This Value
	// Home is the home object of a method.
	Home Value
	// Fields is the class instance field initializer function.
	Fields Value
}
