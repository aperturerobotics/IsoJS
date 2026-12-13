package host

// Start is how a call's work begins.
type Start struct {
	// Kind selects how the call begins.
	Kind StartKind
	// Data reconnects a StartWait call to its durable work.
	Data *HostValue
}
