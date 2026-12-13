package fuel

import "fmt"

// ThrownError wraps a runtime Value thrown as an exception.
type ThrownError struct {
	// Val is the thrown JavaScript value.
	Val Value
}

// Error formats the thrown runtime value.
func (e *ThrownError) Error() string {
	return fmt.Sprintf("thrown value (kind=%d)", e.Val.Kind)
}
