package host

// Promise is a promise object's payload.
type Promise struct {
	// State is the settlement state.
	State PromiseState
	// Result is the fulfillment value or rejection reason once settled.
	Result Value
	// Reactions are the subscriptions waiting for settlement.
	Reactions []Reaction
	// Handled records whether a rejection has ever had a handler.
	Handled bool
	// Thrown records where a rejection was thrown, when known.
	Thrown *Thrown
}
