package host

// ErrorInfo records where an error object failed, for its stack.
type ErrorInfo struct {
	// Kind is the failure's diagnostic kind.
	Kind DiagnosticKind
	// Offset and Source locate the failure, when HasOffset.
	Offset    uint32
	HasOffset bool
	Source    uint32
	// Trace is the stack lines located for it, when HasTrace.
	Trace    string
	HasTrace bool
	// Host marks a failure a host function made.
	Host bool
}
