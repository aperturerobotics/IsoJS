package program

// SnapshotError indicates a snapshot could not be validated or restored.
type SnapshotError struct {
	// Message describes why the snapshot failed.
	Message string
}

// Error implements the error interface.
func (e *SnapshotError) Error() string {
	return e.Message
}

// NewSnapshotError constructs a SnapshotError with the given message.
func NewSnapshotError(message string) *SnapshotError {
	return &SnapshotError{Message: message}
}
