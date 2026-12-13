package run

// SnapshotBase is the VM state a snapshot is taken relative to.
type SnapshotBase struct {
	HeapLen int
	AtomLen int
}
