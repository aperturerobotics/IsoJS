package reach

// Job is a queued promise microtask.
type Job struct {
	// Kind selects which of the other fields the job holds.
	Kind JobKind
	// Reaction is the reaction a JobReaction job runs.
	Reaction Reaction
	// Outcome is the outcome a JobReaction job passes to its reaction.
	Outcome Outcome
	// Promise is the promise a JobThenable job resolves.
	Promise Id
	// Thenable is the object whose then method a JobThenable job calls.
	Thenable Value
	// Then is the then method a JobThenable job calls.
	Then Value
}
