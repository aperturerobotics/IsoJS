package std

import (
	"fmt"
)

// StdError describes a failure setting up the standard library.
type StdError struct {
	// Kind is the class of the failure.
	Kind StdErrorKind
	// Message describes the failure.
	Message string
}

// Error implements the error interface.
func (e *StdError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("the standard library's JavaScript doesn't compile: %s", e.Message)
}
