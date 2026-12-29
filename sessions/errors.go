package sessions

import "errors"

// ThrownError wraps a JavaScript value thrown across a HostCtx operation.
type ThrownError struct {
	// Val is the thrown JavaScript value.
	Val Val
	// Message is an optional formatted description of Val.
	Message string
}

// Error implements the error interface.
func (e *ThrownError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	return "javascript exception"
}

// ThrownVal extracts the thrown JavaScript Val from err if it is a
// *ThrownError.
func ThrownVal(err error) (Val, bool) {
	if te, ok := errors.AsType[*ThrownError](err); ok && te != nil {
		return te.Val, true
	}
	return Val{}, false
}
