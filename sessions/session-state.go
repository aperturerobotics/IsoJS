package sessions

// SessionState stores the value returned by a durable session's top-level evaluation.
type SessionState struct {
	Exports *Value
}
