package run

// ProgramOptions configures one run.
type ProgramOptions struct {
	// TypeScript is true when the source is TypeScript.
	TypeScript bool
	// RunID is the id the run reports.
	RunID string
	// Bindings are the globals defined before the program runs.
	Bindings []Binding
}
