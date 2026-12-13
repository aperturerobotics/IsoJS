package hostfunc

// Resolved is the result of resolving a path in a Namespace.
type Resolved struct {
	// Kind says what the path resolved to.
	Kind ResolvedKind
	// Function is the resolved function when Kind is ResolvedFunction.
	Function *HostFunction
	// Durable is the resolved durable function when Kind is ResolvedDurable.
	Durable *DurableFunction
	// Missing describes the failure when Kind is ResolvedMissing.
	Missing *Failure
}
