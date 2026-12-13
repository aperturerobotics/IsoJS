package object

// CallSite locates a program call: its source offset and loaded module source.
type CallSite struct {
	// Offset is the source offset of the call.
	Offset uint32
	// Source is the index of the loaded module source Offset belongs to.
	Source uint32
}
