package vm

// Failure stores diagnostic metadata attached to an error object.
type Failure struct {
	Kind    DiagnosticKind
	Message string
	Offset  *uint32
	Source  uint32
	Host    bool
	Trace   string
}
