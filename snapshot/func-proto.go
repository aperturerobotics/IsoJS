package snapshot

// FuncProto holds bytecode and metadata for a compiled function.
type FuncProto struct {
	Code    []Op
	IC      []uint64
	NLocals uint32
	Meta    *ProtoMeta
}
