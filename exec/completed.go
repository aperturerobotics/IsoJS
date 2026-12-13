package exec

// Completed holds the tag and output value of a finished task.
type Completed[T any] struct {
	// Tag identifies the task that completed.
	Tag uint32
	// Value is the value the task produced.
	Value T
}
