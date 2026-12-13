package snapshot

// Thrown records where a promise rejection was thrown.
type Thrown struct {
	// Offset is the source offset of the throw.
	Offset uint32
	// Trace is the stack trace at the throw.
	Trace string
	// Source is the index of the source containing the throw.
	Source uint32
}
