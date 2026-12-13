package vm

// FatalError is an error that ends the run, such as a timeout or exhausted memory.
type FatalError struct {
	Kind    DiagnosticKind
	Message string
}
