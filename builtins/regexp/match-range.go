package regexp

// MatchRange holds a half-open UTF-16 code unit span [Start, End).
type MatchRange struct {
	Start int
	End   int
}
