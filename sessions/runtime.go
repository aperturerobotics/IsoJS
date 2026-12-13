package sessions

// Runtime configures and constructs Sessions and LiveSessions.
type Runtime struct {
	Limits         Limits
	HostGlobals    map[string]func(*VM) Value
	BuiltinGlobals map[string]func(*VM) Value
	Compiler       func(source, name string, maxSourceBytes int) (*CompiledModule, *Diagnostic)
}

// NewRuntime creates a Runtime with default limits and compiler.
func NewRuntime() *Runtime {
	return &Runtime{
		HostGlobals:    make(map[string]func(*VM) Value),
		BuiltinGlobals: make(map[string]func(*VM) Value),
		Compiler:       defaultCompileModule,
	}
}
