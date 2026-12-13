package host

// Resolved is what a namespace finds at a path: a function, a durable
// function, or the failure a call of a missing one throws.
type Resolved struct {
	Function *HostFunction
	Durable  *DurableFunction
	Missing  *Failed
}
