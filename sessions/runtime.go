package sessions

// Runtime configures and constructs Sessions and LiveSessions.
type Runtime struct {
	// Limits is the default limits for programs.
	Limits Limits
	// HostGlobals is the globals the host supplies, built for each VM.
	HostGlobals map[string]func(*VM) Value
	// BuiltinGlobals is the built-in globals, built for each VM.
	BuiltinGlobals map[string]func(*VM) Value
	// Compiler compiles source into a module, or returns a diagnostic.
	Compiler func(source, name string, maxSourceBytes int) (*CompiledModule, *Diagnostic)
}

// NewRuntime creates a Runtime with default limits and compiler.
func NewRuntime() *Runtime {
	return &Runtime{
		HostGlobals:    make(map[string]func(*VM) Value),
		BuiltinGlobals: make(map[string]func(*VM) Value),
		Compiler:       defaultCompileModule,
	}
}
