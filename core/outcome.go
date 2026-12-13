package core

// Outcome is the result of executing a compiled program.
type Outcome struct {
	// Data is the program's completion value.
	Data Data
	// Diagnostic is the failure diagnostic, or nil on success.
	Diagnostic *Diagnostic
}
