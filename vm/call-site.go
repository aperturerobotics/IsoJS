package vm

// CallSite describes a source location for stack traces and diagnostics.
type CallSite struct {
	// Source is the id of the source.
	Source uint32
	// Offset is the offset within the source.
	Offset uint32
}
