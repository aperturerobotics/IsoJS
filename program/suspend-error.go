package program

// SuspendError explains why a suspend or session-save request was refused.
// When a suspend fails, the underlying run continues untouched.
type SuspendError struct {
	// Message describes why the run could not suspend.
	Message string
	// Running lists the calls still running.
	Running []RunningCall
}

// Error implements the error interface.
func (e *SuspendError) Error() string {
	return e.Message
}
