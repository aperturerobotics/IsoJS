package vmcore

// Optional is a value that may be absent.
type Optional[T any] struct {
	// Val is the held value, meaningful only when Ok is set.
	Val T
	// Ok is set when a value is held.
	Ok bool
}

// Or returns the held value, or fallback when absent.
func (o Optional[T]) Or(fallback T) T {
	if o.Ok {
		return o.Val
	}
	return fallback
}
