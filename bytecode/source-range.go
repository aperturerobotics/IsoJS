package bytecode

// SourceRange records a [Start, End) byte range in the original source text.
type SourceRange struct {
	// Start is the offset of the first byte.
	Start uint32
	// End is the offset one past the last byte.
	End uint32
}
