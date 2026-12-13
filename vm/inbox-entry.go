package vm

// InboxEntry is a host settlement waiting to be delivered to its promise.
type InboxEntry struct {
	// Promise is the promise to settle.
	Promise Id
	// Settlement is the outcome to deliver.
	Settlement Settlement
}
