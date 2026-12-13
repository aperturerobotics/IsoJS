package bytecode

// SourceRange records a [Start, End) byte range in the original source text.
type SourceRange struct {
	Start uint32
	End   uint32
}
