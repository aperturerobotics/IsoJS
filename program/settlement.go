package program

// Settlement represents the outcome of a completed asynchronous host task.
type Settlement struct {
	// Kind says whether the task resolved or rejected.
	Kind SettlementKind
	// Value is the resolved value.
	Value any
	// Err is the rejection error.
	Err error
}
