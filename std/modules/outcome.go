package modules

// Outcome captures the result of running a program.
type Outcome struct {
	// Value is the value the program produced.
	Value any
	// Diagnostic describes the failure when the program failed.
	Diagnostic *Diagnostic
	// Warnings lists the warnings the run raised.
	Warnings []string
	// Logs lists the lines the program logged.
	Logs []string
	// Truncated is true when the output was cut short.
	Truncated bool
	// Metadata holds extra facts about the run.
	Metadata map[string]any
}
