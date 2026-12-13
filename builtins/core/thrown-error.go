package core

import (
	"fmt"
)

// ThrownError wraps a runtime-thrown Value as a Go error.
type ThrownError struct {
	// Value is the runtime value that was thrown.
	Value Value
}

// Error formats the thrown value as a runtime exception message.
func (e *ThrownError) Error() string {
	return fmt.Sprintf("runtime exception: %v", e.Value)
}
