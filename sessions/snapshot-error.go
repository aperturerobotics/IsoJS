package sessions

// SnapshotError is returned when restoring a session snapshot fails.
type SnapshotError struct {
	// Message is the reason the restore failed.
	Message string
}

// Error implements the error interface by returning the restore failure message.
func (e *SnapshotError) Error() string {
	return e.Message
}
