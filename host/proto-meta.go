package host

// ProtoMeta is the cold, immutable metadata of a FuncProto, shareable by every
// VM that loads it.
type ProtoMeta struct {
	// Pos holds the source offset of each instruction.
	Pos []uint32
	// Captures describes where each upvalue of a closure comes from.
	Captures []Capture
	// Callees names the callee of each nameable call or new instruction, by
	// ascending instruction index.
	Callees []CalleeEntry
	// Sites holds the member sites errors may point at, by ascending
	// instruction index.
	Sites []MemberSite
	// Text is the function's source text as Function.prototype.toString
	// returns it; nil for built-in or compiler-made code.
	Text *TextSpan
	// ICLen is the number of inline-cache words the code uses.
	ICLen uint32
}
