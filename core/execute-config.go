package core

// ExecuteConfig carries all per-run configuration to an Engine.
type ExecuteConfig struct {
	// Translate says how script functions cross to the host.
	Translate Translate
	// Limits sets the resource limits.
	Limits Limits
	// ProgramLines is the program's line range, or nil when it is not set.
	ProgramLines *ProgramLineRange
	// Globals lists the globals defined for the run.
	Globals []NamedGlobal
	// Extensions lists the extensions installed for the run.
	Extensions []Extension
}
