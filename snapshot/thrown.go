package snapshot

// Thrown records where a promise rejection was thrown.
type Thrown struct {
	Offset uint32
	Trace  string
	Source uint32
}
