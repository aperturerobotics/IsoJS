package modules

// Outcome captures the result of running a program.
type Outcome struct {
	Value      any
	Diagnostic *Diagnostic
	Warnings   []string
	Logs       []string
	Truncated  bool
	Metadata   map[string]any
}
