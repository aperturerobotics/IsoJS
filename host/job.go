package host

// Job is a queued promise reaction.
type Job struct {
	// Reaction is the handler to run.
	Reaction Reaction
	// State is the settlement state of the promise that triggered it.
	State PromiseState
	// Value is the settlement value passed to the handler.
	Value Value
}
