package core

import (
	"fmt"
)

// ThrownError wraps a runtime-thrown Value as a Go error.
type ThrownError struct {
	Value Value
}

func (e *ThrownError) Error() string {
	return fmt.Sprintf("runtime exception: %v", e.Value)
}
