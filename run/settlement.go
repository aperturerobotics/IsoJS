package run

// Settlement is how a host call's promise settles.
type Settlement struct {
	// Kind says whether the promise fulfills or rejects.
	Kind SettlementKind
	// Value is the fulfillment value or rejection reason.
	Value Value
}
