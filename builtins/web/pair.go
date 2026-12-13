package web

// Pair is a name-value string entry used by URLSearchParams and Headers.
type Pair struct {
	// Name is the entry name: a USVString for URLSearchParams, a lowercased
	// header name for Headers.
	Name string
	// Value is the entry value.
	Value string
}
