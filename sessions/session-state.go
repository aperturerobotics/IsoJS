package sessions

// SessionState stores the value returned by a durable session's top-level evaluation.
type SessionState struct {
	// Exports is the value the top-level evaluation returned, or nil before it
	// ran.
	Exports *Value
}
