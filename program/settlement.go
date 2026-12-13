package program

// Settlement represents the outcome of a completed asynchronous host task.
type Settlement struct {
	Kind  SettlementKind
	Value any
	Err   error
}
