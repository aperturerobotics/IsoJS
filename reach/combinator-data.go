package reach

// CombinatorData holds references owned by a Promise combinator state.
type CombinatorData struct {
	// Promise is the promise the combinator settles.
	Promise Id
	// Values is the results the combinator has collected so far.
	Values []Value
}
