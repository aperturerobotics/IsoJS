package vm

// InboxEntry is a host settlement waiting to be delivered to its promise.
type InboxEntry struct {
	Promise    Id
	Settlement Settlement
}
