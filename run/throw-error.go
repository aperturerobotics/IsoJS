package run

// ThrowError carries a thrown JavaScript value through Go error returns.
type ThrowError struct {
	// Value is the thrown value.
	Value Value
}

// Error implements the error interface.
func (e *ThrowError) Error() string { return "uncaught JavaScript exception" }
