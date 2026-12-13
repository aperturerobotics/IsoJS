package exec

// Poll holds the outcome of polling a Future.
type Poll[T any] struct {
	// Value is the produced value, valid when Ready is true.
	Value T
	// Ready reports whether the future has completed.
	Ready bool
}
