package run

// RuntimeSetup is a runtime's fixed configuration.
type RuntimeSetup struct {
	// Limits are the limits runs start with.
	Limits Limits
	// CompileStackBytes is the stack budget for compiling, with 0 replaced by a
	// default.
	CompileStackBytes int
	// Compiler compiles source, or DefaultCompiler when nil.
	Compiler CompilerFunc
	// Boot is the boot image runs start from, or nil.
	Boot *BootImage
	// BootErr is the diagnostic the boot failed with, which fails every run.
	BootErr *Diagnostic
	// HostGlobals are the globals the host provides.
	HostGlobals map[string]Value
	// ScopeIDs are the scope ids that go into the hosts id.
	ScopeIDs []string
	// Modules are the compiled modules by name.
	Modules map[string]*CompiledModule
	// Translate is the translate setting handed to each run's host.
	Translate bool
	// Clock is the time provider handed to each run's host.
	Clock func() float64
	// Random is the random number provider handed to each run's host.
	Random func() float64
	// ProgramLines is the line range of the program within the compiled source, or
	// nil.
	ProgramLines *[2]uint32
	// Locale is the locale each VM uses.
	Locale string
	// MeasureHeap is a flag this package does not read.
	MeasureHeap bool
	// RunHook replaces the default driver of a started run, or is nil.
	RunHook RunHook
}

// BootImage returns the boot image or the diagnostic its boot failed with; ok is false without one.
func (s *RuntimeSetup) BootImage() (*BootImage, *Diagnostic, bool) {
	if s.BootErr != nil {
		return nil, s.BootErr, true
	}
	if s.Boot != nil {
		return s.Boot, nil, true
	}
	return nil, nil, false
}

// GlobalsFor returns the host globals a run sees.
func (s *RuntimeSetup) GlobalsFor(_ *Run) map[string]Value {
	out := make(map[string]Value, len(s.HostGlobals))
	for k, v := range s.HostGlobals {
		out[k] = v
	}
	return out
}

// compiler returns the configured compiler, or DefaultCompiler.
func (s *RuntimeSetup) compiler() CompilerFunc {
	if s.Compiler != nil {
		return s.Compiler
	}
	return DefaultCompiler
}
