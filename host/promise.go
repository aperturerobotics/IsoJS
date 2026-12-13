package host

// Promise is a promise object's payload.
type Promise struct {
	State     PromiseState
	Result    Value
	Reactions []Reaction
	// Handled records whether a rejection has ever had a handler.
	Handled bool
	// Thrown records where a rejection was thrown, when known.
	Thrown *Thrown
}
