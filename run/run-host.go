package run

// RunHost is the host side of a run: its globals, providers, and bookkeeping.
type RunHost struct {
	Globals     map[string]Value
	Modules     map[string]*CompiledModule
	Translate   bool
	Run         *Run
	Clock       func() float64
	Random      func() float64
	ScopeIDs    []string
	Boot        *BootImage
	Meter       Meter
	Tasks       []HostTask
	Unhandled   []Unhandled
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
