package run

// SnapshotError reports a state that cannot resume.
type SnapshotError struct {
	// Message is the error text, which Error returns.
	Message string
}

// Error implements the error interface.
func (e *SnapshotError) Error() string { return e.Message }

// NewSnapshotError returns a snapshot error with message.
func NewSnapshotError(message string) *SnapshotError { return &SnapshotError{Message: message} }
