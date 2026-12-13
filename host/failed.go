package host

// Failed is a host call's failure: its kind, message and suggestions.
type Failed struct {
	kind        DiagnosticKind
	message     HostString
	suggestions []HostString
}

// Parts returns the failure's kind, message and suggestions.
func (f *Failed) Parts() (DiagnosticKind, HostString, []HostString) {
	return f.kind, f.message, f.suggestions
}
