package vm

// FatalError is an error that ends the run, such as a timeout or exhausted memory.
type FatalError struct {
	// Kind is the diagnostic kind.
	Kind DiagnosticKind
	// Message is the error text.
	Message string
}
