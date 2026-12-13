package reach

// Job is a queued promise microtask.
type Job struct {
	Kind     JobKind
	Reaction Reaction
	Outcome  Outcome
	Promise  Id
	Thenable Value
	Then     Value
}
