package run

// RuntimeSetup is a runtime's fixed configuration.
type RuntimeSetup struct {
	Limits            Limits
	CompileStackBytes int
	Compiler          CompilerFunc
	Boot              *BootImage
	BootErr           *Diagnostic
	HostGlobals       map[string]Value
	ScopeIDs          []string
	Modules           map[string]*CompiledModule
	Translate         bool
	Clock             func() float64
	Random            func() float64
	ProgramLines      *[2]uint32
	Locale            string
	MeasureHeap       bool
	RunHook           RunHook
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
