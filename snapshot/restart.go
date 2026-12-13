package snapshot

// Restart represents a suspended host call queued to restart upon resume.
type Restart struct {
	// Call is the call sequence number.
	Call uint64
	// Label is the call label.
	Label string
	// Kind is the call kind.
	Kind CallKind
	// Promise is the promise to settle with the call result.
	Promise ID
	// Args are the call arguments.
	Args []HostValue
	// Key is the call key recorded for the call.
	Key string
	// DurableData is the recorded durable state, or nil when not started.
	DurableData *Data
}
