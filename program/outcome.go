package program

// Outcome represents the completed result of a program or session call.
type Outcome struct {
	// Value is the value the run produced.
	Value any
	// Err is the failure diagnostic, or nil on success.
	Err *Diagnostic
	// Warnings lists non fatal diagnostics.
	Warnings []string
	// Logs lists the logged lines.
	Logs []string
	// Truncated reports whether the logged output was cut short.
	Truncated bool
	// Metadata is the run's final metadata.
	Metadata any
}
