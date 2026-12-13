package snapshot

// InboxEntry pairs a target promise ID with a host settlement.
type InboxEntry struct {
	Promise    ID
	Settlement Settlement
}
