package host

// Settled is a host call's outcome, with what converting it needs.
type Settled struct {
	// Result is the outcome the host call produced.
	Result Held
	// Label names the call in conversion errors.
	Label string
	// Owner is the global host function whose snapshot hooks save functions
	// in the value, or "".
	Owner string
	// Site is the call's source site, where an error converting its value points.
	Site *CallSite
}
