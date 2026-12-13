package run

// FatalError ends a run outright, whatever handlers the program has (a limit, an internal failure).
type FatalError struct {
	// Kind classifies the failure.
	Kind DiagnosticKind
	// Message is the error text.
	Message string
}
