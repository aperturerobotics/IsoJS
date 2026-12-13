package sessions

// SuspendError is returned when saving a session snapshot is refused.
type SuspendError struct {
	Refusal Refusal
	Message string
}

// Error implements the error interface by returning the refusal message.
func (e *SuspendError) Error() string {
	return e.Message
}
