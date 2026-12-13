package modules

// Diagnostic describes a parse, compile, or execution failure.
type Diagnostic struct {
	// Kind is the class of the failure.
	Kind DiagnosticKind
	// Message describes the failure.
	Message string
	// Location is the position of the failure in the source, when known.
	Location *Location
	// Suggestions lists fixes for the failure.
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
