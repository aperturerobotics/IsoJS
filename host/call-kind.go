package host

// CallKind is how a call in flight behaves on suspend.
type CallKind struct {
	// Kind selects how the call behaves on suspend.
	Kind CallKindType
	// Data is the durable work's data, set for a CallDurable.
	Data *DurableData
	// Durable is the durable function that started the work, set for a CallDurable.
	Durable *DurableFunction
	// Call is the durable call handle, set for a CallDurable.
	Call *DurableCall
}
