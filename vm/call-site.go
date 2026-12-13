package vm

// CallSite describes a source location for stack traces and diagnostics.
type CallSite struct {
	Source uint32
	Offset uint32
}
