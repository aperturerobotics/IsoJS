package run

// Diagnostic describes a failure or warning reported to the host.
type Diagnostic struct {
	// Kind classifies the failure or warning.
	Kind DiagnosticKind
	// Message is the text shown to the host.
	Message HostString
	// Location is where in the source it happened, or nil when unknown.
	Location *Location
	// Suggestions are hints the host can show with the message.
	Suggestions []HostString
}
