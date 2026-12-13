package program

// Snapshot holds the captured, serializable state of a suspended run or session.
type Snapshot struct {
	Header SnapshotHeader
	Data   []byte
}
