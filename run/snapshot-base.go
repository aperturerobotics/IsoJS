package run

// SnapshotBase is the VM state a snapshot is taken relative to.
type SnapshotBase struct {
	// HeapLen is the number of heap objects at that point.
	HeapLen int
	// AtomLen is the number of atoms at that point.
	AtomLen int
}
