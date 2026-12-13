package host

// Resolved is what a namespace finds at a path: a function, a durable
// function, or the failure a call of a missing one throws.
type Resolved struct {
	// Function is the host function found, if any.
	Function *HostFunction
	// Durable is the durable function found, if any.
	Durable *DurableFunction
	// Missing is the failure a call of a missing function throws.
	Missing *Failed
}
