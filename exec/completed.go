package exec

// Completed holds the tag and output value of a finished task.
type Completed[T any] struct {
	Tag   uint32
	Value T
}
