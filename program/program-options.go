package program

// ProgramOptions configures per-program execution options.
type ProgramOptions struct {
	// TimeoutMS is the wall clock budget in milliseconds.
	TimeoutMS int64
	// MaxSteps is the step budget.
	MaxSteps uint64
}
