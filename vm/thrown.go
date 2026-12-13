package vm

// Thrown records the source location where an exception was originally thrown.
type Thrown struct {
	// Source is the id of the source the exception was thrown in.
	Source uint32
	// Offset is the source offset the exception was thrown at.
	Offset uint32
	// Stack is the stack text captured at the throw.
	Stack string
}
