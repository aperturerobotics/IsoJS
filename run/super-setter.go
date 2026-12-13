package run

// SuperSetter holds a program setter, its receiver, and the assigned value returned by PutSuper.
type SuperSetter struct {
	// Setter is the setter function to call.
	Setter Value
	// Receiver is the receiver to call it on.
	Receiver Value
	// Value is the value that was assigned.
	Value Value
}
