package host

// Diagnostic describes why a run failed.
type Diagnostic struct {
	// Kind classifies the failure.
	Kind DiagnosticKind
	// Message describes the failure.
	Message string
	// Stack is the rendered JS stack, when known.
	Stack string
	// Suggestions are optional hints for fixing the failure.
	Suggestions []string
}

// Error implements error.
func (d *Diagnostic) Error() string { return d.Kind.String() + ": " + d.Message }
