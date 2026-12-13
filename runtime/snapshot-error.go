package runtime

// SnapshotError describes why a Snapshot could not be restored or resumed.
type SnapshotError struct {
	// Reason says why the snapshot could not be used.
	Reason string
}

// Error returns the reason.
func (e SnapshotError) Error() string { return e.Reason }
