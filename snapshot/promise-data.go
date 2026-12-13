package snapshot

// PromiseData holds the internal state of a JS Promise.
type PromiseData struct {
	// State is the settlement state.
	State PromiseState
	// Result is the fulfillment value or rejection reason once settled.
	Result Value
	// Reactions are the handlers waiting for settlement.
	Reactions []Reaction
	// Thrown records where a rejection was thrown, when known.
	Thrown *Thrown
}
