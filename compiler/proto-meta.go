package compiler

// ProtoMeta holds out-of-line metadata for a compiled function prototype.
type ProtoMeta struct {
	// Pos holds the source offset of each instruction, parallel to the code.
	Pos []uint32
	// Captures lists how the closure captures bindings from the enclosing function.
	Captures []Capture
	// Callees pairs the code index of each call with the atom of its callee name, for error messages.
	Callees [][2]uint32
	// Sites records, for each member access, its code index and the source offsets of the object and key expressions.
	Sites [][3]uint32
	// Text is the start and end source offsets of the function text, or nil when it is not retained.
	Text *[2]uint32
	// ICLen is the number of inline-cache slots the code uses.
	ICLen uint32
}
