package snapshot

// InboxEntry pairs a target promise ID with a host settlement.
type InboxEntry struct {
	// Promise is the promise to settle.
	Promise ID
	// Settlement is the outcome to deliver.
	Settlement Settlement
}
