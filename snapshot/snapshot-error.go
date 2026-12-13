package snapshot

// SnapshotError explains why a snapshot cannot be parsed or resumed.
type SnapshotError struct {
	// Message is the error text.
	Message string
}

// Error returns the error text.
func (e *SnapshotError) Error() string { return e.Message }
