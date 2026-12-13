package snapshot

// SnapshotError explains why a snapshot cannot be parsed or resumed.
type SnapshotError struct {
	Message string
}

func (e *SnapshotError) Error() string { return e.Message }
