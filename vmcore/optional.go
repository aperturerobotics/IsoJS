package vmcore

// Optional is a value that may be absent.
type Optional[T any] struct {
	Val T
	Ok  bool
}

// Or returns the held value, or fallback when absent.
func (o Optional[T]) Or(fallback T) T {
	if o.Ok {
		return o.Val
	}
	return fallback
}
