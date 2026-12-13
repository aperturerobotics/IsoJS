package syntax

// Span represents a [Start, End) byte range in the source text.
type Span struct {
	Start uint32
	End   uint32
}
