package runtime

// Diagnostic describes a compiler or runtime error/warning.
type Diagnostic struct {
	Kind    DiagnosticKind
	Message HostString
	Line    uint32
}

// Error implements the error interface.
func (d Diagnostic) Error() string {
	return d.Message.ToStringLossy()
}

// MessageLossy returns the diagnostic message with unpaired surrogates replaced.
func (d Diagnostic) MessageLossy() string {
	return d.Message.ToStringLossy()
}
