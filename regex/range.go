package regex

// Range is a half-open [Start, End) UTF-16 code-unit span.
type Range struct {
	// Start is the offset of the first code unit in the span.
	Start int
	// End is the offset just past the last code unit in the span.
	End int
	// Valid is whether the group took part in the match; an unmatched group is not
	// valid.
	Valid bool
}
