package vm

// BoundData holds the target callable, bound receiver, and prepended arguments.
type BoundData struct {
	// Target is the function the bound function calls.
	Target Value
	// This is the receiver the bound function passes.
	This Value
	// Args is the arguments placed before the call's own arguments.
	Args []Value
}
