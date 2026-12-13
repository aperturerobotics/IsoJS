package run

// PromiseData is a promise's state.
type PromiseData struct {
	// State is whether the promise is pending, fulfilled or rejected.
	State PromiseState
	// Value is the fulfillment value or rejection reason once settled.
	Value Value
	// Handled is true when a rejection is already handled, so settling does not
	// report it as unhandled.
	Handled bool
	// Thrown is where a rejection was thrown, or nil.
	Thrown *ThrowSite
}
