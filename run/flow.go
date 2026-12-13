package run

// Flow is returned by ForOf body hooks to advance, stop, or issue a callback call.
type Flow struct {
	Kind FlowKind
	Val  Value
	Step Step
}
