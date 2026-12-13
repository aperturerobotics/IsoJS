package core

// ExecuteConfig carries all per-run configuration to an Engine.
type ExecuteConfig struct {
	Translate    Translate
	Limits       Limits
	ProgramLines *ProgramLineRange
	Globals      []NamedGlobal
	Extensions   []Extension
}
