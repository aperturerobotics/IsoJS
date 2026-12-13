package run

// Unhandled is a rejected promise nothing handled.
type Unhandled struct {
	// Promise is the rejected promise.
	Promise ID
	// Reason is the rejection reason.
	Reason Value
}
