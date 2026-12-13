package vm

// ClosureData holds the function prototype and captured cell indices of a closure.
type ClosureData struct {
	// Proto is the function prototype.
	Proto *FuncProto
	// Upvals is the cell indexes of the captured variables.
	Upvals []uint32
	// Home is the object super reads from: a method's class prototype or
	// constructor, or NoID.
	Home Id
	// This is the this value of the frame that created an arrow, which
	// every call of the arrow receives in place of its receiver; it is
	// unused for other functions.
	This Value
	// Fields is a class constructor's instance-field initializer, which
	// defines the fields on this, or undefined when the class has none.
	Fields Value
}
