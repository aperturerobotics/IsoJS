package host

// BoundFn is the payload of a function made by Function.prototype.bind.
type BoundFn struct {
	// Target is the function being bound.
	Target ID
	// This is the bound receiver.
	This Value
	// Args are the bound leading arguments.
	Args []Value
}
