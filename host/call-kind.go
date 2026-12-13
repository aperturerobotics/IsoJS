package host

// CallKind is how a call in flight behaves on suspend.
type CallKind struct {
	Kind CallKindType
	// Data, Durable and Call are set for a CallDurable.
	Data    *DurableData
	Durable *DurableFunction
	Call    *DurableCall
}
