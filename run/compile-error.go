package run

// CompileError is a failure to parse or compile.
type CompileError struct {
	Kind    DiagnosticKind
	Message string
	Offset  *uint32
}

// Error implements the error interface.
func (e *CompileError) Error() string { return e.Message }
