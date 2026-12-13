package syntax

// Span represents a [Start, End) byte range in the source text.
type Span struct {
	// Start is the inclusive start byte offset.
	Start uint32
	// End is the exclusive end byte offset.
	End uint32
}
