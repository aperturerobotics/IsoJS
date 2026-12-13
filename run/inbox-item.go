package run

// InboxItem is a completed host call waiting to settle its promise.
type InboxItem struct {
	// Promise is the promise to settle.
	Promise ID
	// Settlement is how to settle it.
	Settlement Settlement
}
