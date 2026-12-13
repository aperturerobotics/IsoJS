package run

// RunHost is the host side of a run: its globals, providers, and bookkeeping.
type RunHost struct {
	// Globals are the host globals by name.
	Globals map[string]Value
	// Modules are the compiled modules by name.
	Modules map[string]*CompiledModule
	// Translate is the runtime's translate setting, which this package stores and
	// does not read.
	Translate bool
	// Run is the run's record.
	Run *Run
	// Clock is the time provider.
	Clock func() float64
	// Random is the random number provider.
	Random func() float64
	// ScopeIDs are the scope ids that go into the hosts id.
	ScopeIDs []string
	// Boot is the boot image the run started from, or nil.
	Boot *BootImage
	// Meter counts the run's work.
	Meter Meter
	// Tasks are the host tasks started and not yet collected.
	Tasks []HostTask
	// Unhandled are the rejected promises nothing handled, in the order they were
	// rejected.
	Unhandled []Unhandled
	// Suggestions are the hints to report with a failure, by the id of the error
	// object.
	Suggestions map[ID][]HostString
	// BlockStep parks a cooperative host call on the driving thread (NativeEntryPause with sub != 0).
	BlockStep func(vm *VM, sub uint16) (Step, error)
}

// NewRunHost returns the host side of run.
func NewRunHost(globals map[string]Value, modules map[string]*CompiledModule, translate bool, run *Run) *RunHost {
	if globals == nil {
		globals = map[string]Value{}
	}
	return &RunHost{Globals: globals, Modules: modules, Translate: translate, Run: run, Suggestions: map[ID][]HostString{}}
}

// SetProviders installs the clock and random providers.
func (h *RunHost) SetProviders(clock, random func() float64) {
	h.Clock = clock
	h.Random = random
}

// SetExtra installs the scope ids and the boot image.
func (h *RunHost) SetExtra(scopeIDs []string, boot *BootImage) {
	h.ScopeIDs = append([]string(nil), scopeIDs...)
	h.Boot = boot
}
