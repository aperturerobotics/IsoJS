package run

// Diagnostic describes a failure or warning reported to the host.
type Diagnostic struct {
	Kind        DiagnosticKind
	Message     HostString
	Location    *Location
	Suggestions []HostString
}
