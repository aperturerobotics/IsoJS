package core

// Outcome is the result of executing a compiled program.
type Outcome struct {
	Data       Data
	Diagnostic *Diagnostic
}
