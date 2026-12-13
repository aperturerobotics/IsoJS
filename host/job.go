package host

// Job is a queued promise reaction.
type Job struct {
	Reaction Reaction
	State    PromiseState
	Value    Value
}
