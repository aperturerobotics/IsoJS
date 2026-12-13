package run

// CompileError is a failure to parse or compile.
type CompileError struct {
	// Kind classifies the failure.
	Kind DiagnosticKind
	// Message is the error text, which Error returns.
	Message string
	// Offset is the source offset of the failure, or nil when unknown.
	Offset *uint32
}

// Error implements the error interface.
func (e *CompileError) Error() string { return e.Message }
