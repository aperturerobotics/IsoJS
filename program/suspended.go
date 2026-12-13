package program

// Suspended holds the serialized state of a suspended run, which Resume can
// continue in the same or another compatible process.
type Suspended struct {
	State Snapshot
}
