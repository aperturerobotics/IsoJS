package bytecode

// ProtoMeta holds cold metadata for a compiled function prototype.
type ProtoMeta struct {
	// Pos holds the source offset of each instruction, parallel to the code.
	Pos []uint32
	// Captures lists how the closure captures bindings from the enclosing
	// function.
	Captures []Capture
	// Callees names the callee of each call site.
	Callees []CalleeInfo
	// Sites records the source offsets of each member access.
	Sites []MemberSite
	// Text is the source range of the function text, or nil when it is not
	// retained.
	Text *SourceRange
	// ICLen is the number of inline cache slots the code uses.
	ICLen uint32
}
