package snapshot

// SessionState holds optional session-level exports.
type SessionState struct {
	// Exports is the exports object of the session, or nil before it is created.
	Exports *Value
}
