package run

// ThrowSite records where a value was thrown.
type ThrowSite struct {
	// Source is the module source tag of the throwing code, with 0 meaning the
	// program itself.
	Source uint32
	// Offset is the source offset of the throw, or nil when unknown.
	Offset *uint32
	// Trace is the stack trace text to show instead of one built from Source and
	// Offset, or nil.
	Trace *string
}
