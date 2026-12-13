package host

// TextSpan is a byte range [Start, End) of program source.
type TextSpan struct {
	// Start is the first source offset of the span.
	Start uint32
	// End is the source offset just past the span.
	End uint32
}
