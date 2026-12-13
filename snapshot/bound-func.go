package snapshot

// BoundFunc holds target, receiver, and bound arguments for Function.prototype.bind.
type BoundFunc struct {
	// Target is the function being bound.
	Target Value
	// This is the bound receiver.
	This Value
	// Args are the bound leading arguments.
	Args []Value
}
