package collector

// SnapshotBase records the permanent boot/snapshot floor indices below which
// objects, cells, strings, and atoms are never swept or truncated.
type SnapshotBase struct {
	Heap  int
	Cells int
	Bufs  int
	Atoms int
}
