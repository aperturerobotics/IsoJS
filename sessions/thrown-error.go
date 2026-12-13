package sessions

// ThrownError wraps a JavaScript exception value thrown during a HostCtx operation.
type ThrownError struct {
	// Val is the thrown value.
	Val Val
}

// Error implements the error interface; the thrown value is available via Val or ThrownVal.
func (e *ThrownError) Error() string {
	return "javascript exception"
}
