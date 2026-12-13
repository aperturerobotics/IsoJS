package vm

// Thrown records the source location where an exception was originally thrown.
type Thrown struct {
	Source uint32
	Offset uint32
	Stack  string
}
