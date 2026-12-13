package program

// Snapshot holds the captured, serializable state of a suspended run or session.
type Snapshot struct {
	// Header describes the run the data belongs to.
	Header SnapshotHeader
	// Data is the encoded VM state.
	Data []byte
}
