package program

// SuspendError explains why a suspend or session-save request was refused.
// When a suspend fails, the underlying run continues untouched.
type SuspendError struct {
	Message string
	Running []RunningCall
}

// Error implements the error interface.
func (e *SuspendError) Error() string {
	return e.Message
}
