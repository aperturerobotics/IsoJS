package regexp

// Match holds the overall match span and optional capture group spans in UTF-16 code units.
type Match struct {
	Start      int
	End        int
	Captures   []*MatchRange
	GroupNames []string
}
