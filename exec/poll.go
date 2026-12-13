package exec

// Poll holds the outcome of polling a Future.
type Poll[T any] struct {
	Value T
	Ready bool
}
