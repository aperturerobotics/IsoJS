package run

// Runtime runs programs with one configuration.
type Runtime struct {
	setup RuntimeSetup
}

// NewRuntime returns a runtime for setup, defaulting its compile stack to RunStackBudget.
func NewRuntime(setup RuntimeSetup) *Runtime {
	if setup.CompileStackBytes == 0 {
		setup.CompileStackBytes = RunStackBudget
	}
	return &Runtime{setup: setup}
}

// Setup returns the runtime's configuration.
func (rt *Runtime) Setup() *RuntimeSetup { return &rt.setup }
