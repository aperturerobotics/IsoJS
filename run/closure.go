package run

// Closure is a function made from bytecode.
type Closure struct {
	// Proto is the function body the closure runs.
	Proto *FuncProto
	// Upvals holds the captured variable values.
	Upvals []Value
	// This is a captured this value, which this package only ever sets to
	// undefined.
	This Value
	// Home is the home object of a method or class constructor, which HomeOf
	// returns.
	Home Value
	// Fields is the field initializer function a class constructor runs for new
	// instances, or undefined.
	Fields Value
}
