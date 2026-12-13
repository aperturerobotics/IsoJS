package object

// CallSite locates a program call: its source offset and loaded module source.
type CallSite struct {
	Offset uint32
	Source uint32
}
