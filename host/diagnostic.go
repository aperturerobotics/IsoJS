package host

// Diagnostic describes why a run failed.
type Diagnostic struct {
	Kind    DiagnosticKind
	Message string
	// Stack is the rendered JS stack, when known.
	Stack       string
	Suggestions []string
}

// Error implements error.
func (d *Diagnostic) Error() string { return d.Kind.String() + ": " + d.Message }
