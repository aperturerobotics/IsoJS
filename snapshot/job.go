package snapshot

// Job represents a queued microtask job.
type Job struct {
	Callee Value
	This   Value
	Args   []Value
}
