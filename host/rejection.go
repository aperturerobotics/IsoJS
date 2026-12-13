package host

// Rejection is a rejected promise nothing handled yet, with its reason.
type Rejection struct {
	// Promise is the rejected promise.
	Promise ID
	// Reason is the rejection reason.
	Reason Value
}
