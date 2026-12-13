package bytecode

// CalleeInfo records the source name of a call site at a bytecode offset.
type CalleeInfo struct {
	PC   uint32
	Name string
}
