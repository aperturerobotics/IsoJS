package run

// Settlement is how a host call's promise settles.
type Settlement struct {
	Kind  SettlementKind
	Value Value
}
