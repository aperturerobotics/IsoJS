package vm

// Res represents the outcome of a VM operation that returns either a Value or a thrown Value.
type Res struct {
	// Value is the result of a normal completion.
	Value Value
	// Err is the thrown value of an abrupt completion.
	Err Value
	// IsErr reports whether the completion threw.
	IsErr bool
}
