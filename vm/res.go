package vm

// Res represents the outcome of a VM operation that returns either a Value or a thrown Value.
type Res struct {
	Value Value
	Err   Value
	IsErr bool
}
