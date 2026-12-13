package collector

// SnapshotBase records the permanent boot/snapshot floor indices below which
// objects, cells, strings, and atoms are never swept or truncated.
type SnapshotBase struct {
	// Heap is the number of objects in the snapshot base.
	Heap int
	// Cells is the number of closure cells in the snapshot base.
	Cells int
	// Bufs is the number of string buffers in the snapshot base.
	Bufs int
	// Atoms is the number of atoms in the snapshot base.
	Atoms int
}
