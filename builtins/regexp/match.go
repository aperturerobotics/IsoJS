package regexp

// Match holds the overall match span and optional capture group spans in UTF-16 code units.
type Match struct {
	// Start is the UTF-16 code unit index at which the whole match starts.
	Start int
	// End is the UTF-16 code unit index just past the whole match.
	End int
	// Captures holds the span of each capture group in order, with nil for a group
	// that did not take part.
	Captures []*MatchRange
	// GroupNames holds the name of each capture group in order, empty for an
	// unnamed group.
	GroupNames []string
}
