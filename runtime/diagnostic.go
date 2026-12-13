package runtime

// Diagnostic describes a compiler or runtime error/warning.
type Diagnostic struct {
	// Kind is the category of the diagnostic.
	Kind DiagnosticKind
	// Message is the human readable description.
	Message HostString
	// Line is the source line the diagnostic points at.
	Line uint32
}

// Error implements the error interface.
func (d Diagnostic) Error() string {
	return d.Message.ToStringLossy()
}

// MessageLossy returns the diagnostic message with unpaired surrogates replaced.
func (d Diagnostic) MessageLossy() string {
	return d.Message.ToStringLossy()
}
