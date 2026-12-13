package run

// Flow is returned by ForOf body hooks to advance, stop, or issue a callback call.
type Flow struct {
	// Kind says whether to advance, stop or call.
	Kind FlowKind
	// Val is the stop value, used by FlowKindStop.
	Val Value
	// Step is the callback call to make, used by FlowKindCall.
	Step Step
}
