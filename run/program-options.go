package run

// ProgramOptions configures one run.
type ProgramOptions struct {
	TypeScript bool
	RunID      string
	Bindings   []Binding
}
