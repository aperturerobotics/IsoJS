package runtime

import (
	"slices"
)

// ProgramOptions configures one program run.
type ProgramOptions struct {
	bindings   []Binding
	runID      string
	typescript bool
}

// NewProgramOptions returns default ProgramOptions.
func NewProgramOptions() ProgramOptions {
	return ProgramOptions{}
}

// Typescript returns a copy of ProgramOptions with TypeScript mode set.
func (o ProgramOptions) Typescript(enabled bool) ProgramOptions {
	o.typescript = enabled
	return o
}

// Bindings returns a copy of ProgramOptions with outer-scope read-only bindings.
func (o ProgramOptions) Bindings(bindings []Binding) ProgramOptions {
	o.bindings = slices.Clone(bindings)
	return o
}

// RunID returns a copy of ProgramOptions with an explicit run identifier.
func (o ProgramOptions) RunID(runID string) ProgramOptions {
	o.runID = runID
	return o
}
