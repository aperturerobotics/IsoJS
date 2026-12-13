package runtime

// SnapshotError describes why a Snapshot could not be restored or resumed.
type SnapshotError struct {
	Reason string
}

func (e SnapshotError) Error() string { return e.Reason }
