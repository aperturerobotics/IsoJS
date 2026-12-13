package snapshot

// Job represents a queued microtask job.
type Job struct {
	// Callee is the function to call.
	Callee Value
	// This is the receiver.
	This Value
	// Args are the call arguments.
	Args []Value
}
