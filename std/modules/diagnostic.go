package modules

// Diagnostic describes a parse, compile, or execution failure.
type Diagnostic struct {
	Kind        DiagnosticKind
	Message     string
	Location    *Location
	Suggestions []string
}

// Error implements the error interface.
func (d Diagnostic) Error() string {
	return d.Message
}

// MessageLossy returns the diagnostic message text.
func (d Diagnostic) MessageLossy() string {
	return d.Message
}
