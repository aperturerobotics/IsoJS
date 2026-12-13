package snapshot

// Op represents a single bytecode instruction.
// GetProp, SetProp, GetMethod, and GetPropLocal carry an ephemeral IC slot in IC
// (or upper 16 bits of A for GetPropLocal) that is omitted from logical bytecode hashes.
type Op struct {
	// Kind is the opcode.
	Kind OpKind
	// A is the opcode operand.
	A uint32
	// IC is the inline cache slot; it is omitted from logical bytecode hashes.
	IC uint32
}
