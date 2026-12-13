package host

// Start is how a call's work begins.
type Start struct {
	Kind StartKind
	Data *HostValue
}
