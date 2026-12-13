package snapshot

// Reaction is a promise fulfillment/rejection handler.
type Reaction struct {
	// Promise is the derived promise the handler settles.
	Promise ID
	// Handler is the function to call on settlement.
	Handler Value
	// Kind selects whether the handler runs on fulfillment or rejection.
	Kind uint8
}
