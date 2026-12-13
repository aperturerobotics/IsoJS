package hostfunc

// Resolved is the result of resolving a path in a Namespace.
type Resolved struct {
	Kind     ResolvedKind
	Function *HostFunction
	Durable  *DurableFunction
	Missing  *Failure
}
