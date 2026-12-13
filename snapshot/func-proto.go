package snapshot

// FuncProto holds bytecode and metadata for a compiled function.
type FuncProto struct {
	// Code is the instruction sequence.
	Code []Op
	// IC holds the inline cache slots; they are not part of the logical hash.
	IC []uint64
	// NLocals is the number of local slots the frame needs.
	NLocals uint32
	// Meta holds debug information.
	Meta *ProtoMeta
}
