package regexp

// MatchRange holds a half-open UTF-16 code unit span [Start, End).
type MatchRange struct {
	// Start is the UTF-16 code unit index at which the span starts.
	Start int
	// End is the UTF-16 code unit index just past the span.
	End int
}
