package snapshot

// Reaction is a promise fulfillment/rejection handler.
type Reaction struct {
	Promise ID
	Handler Value
	Kind    uint8
}
