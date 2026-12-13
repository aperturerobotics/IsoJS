package sessions

// Program manages the VM lifecycle for a Session or LiveSession.
type Program struct {
	vm *VM
	rt *Runtime
}

// NewProgram creates a Program backed by a fresh VM.
func NewProgram(rt *Runtime, code Code, opts ProgramOptions, live bool) *Program {
	// Build the VM from the per-program limits (falling back to the runtime's) and copy in
	// the runtime's host globals, builtin globals, and the program's metadata.
	limits := rt.Limits
	if opts.Limits != nil {
		limits = *opts.Limits
	}
	vm := NewVM(limits)
	for k, v := range rt.HostGlobals {
		vm.HostGlobals[k] = v
	}
	for k, v := range rt.BuiltinGlobals {
		vm.BuiltinGlobals[k] = v
	}
	for k, v := range opts.Metadata {
		vm.Host.Metadata[k] = v
	}
	vm.Session = &SessionState{}
	if live {
		vm.Live = NewLiveRoots()
	}

	// Compile (when given source) and evaluate the startup module into Session.Exports.
	p := &Program{vm: vm, rt: rt}
	mod := code.Module
	if mod == nil && code.Source != "" {
		compiler := rt.Compiler
		if compiler == nil {
			compiler = defaultCompileModule
		}
		var diag *Diagnostic
		mod, diag = compiler(code.Source, code.Name, vm.Limits.SourceLimit())
		if diag != nil {
			vm.Fatal = diag
			return p
		}
	}
	if mod != nil {
		res, errVal := evalCompiledInSession(vm, mod)
		if errVal != nil {
			vm.Fatal = &Diagnostic{Kind: DiagnosticRuntimeError, Message: FormatValReadonly(vm, *errVal)}
		} else {
			vm.Session.Exports = &res
		}
	}
	return p
}

func (p *Program) evalModule(source, name string) Outcome {
	// Reject compilation if the program has no VM or has already terminated fatally.
	vm := p.sessionVM()
	if vm == nil || vm.Fatal != nil {
		return p.driveSessionGuarded(nil)
	}
	compiler := p.rt.Compiler
	if compiler == nil {
		compiler = defaultCompileModule
	}
	compiled, diag := compiler(source, name, vm.Limits.SourceLimit())
	if diag != nil {
		return Outcome{
			Err:      diag,
			Metadata: cloneMetadata(vm.Host.Metadata),
		}
	}
	return p.driveSessionGuarded(func(vm *VM) (Value, *Value) {
		return evalCompiledInSession(vm, compiled)
	})
}

func (p *Program) sessionVM() *VM {
	if p == nil {
		return nil
	}
	return p.vm
}

func (p *Program) driveSessionGuarded(fn func(vm *VM) (Value, *Value)) Outcome {
	// A closed session or a VM that already failed fatally is reported without running fn.
	vm := p.sessionVM()
	if vm == nil {
		return Outcome{Err: &Diagnostic{Kind: DiagnosticExecutionFailure, Message: "session has no active VM"}}
	}
	if vm.Fatal != nil {
		return Outcome{Err: vm.Fatal, Metadata: cloneMetadata(vm.Host.Metadata)}
	}

	// Run fn, drain queued jobs unless it failed fatally, and capture the logs and metadata.
	res, errVal := fn(vm)
	if vm.Fatal == nil {
		vm.DrainJobs()
	}
	logs := vm.TakeLogs()
	meta := cloneMetadata(vm.Host.Metadata)

	// Report a fatal diagnostic first, then a thrown value, and otherwise the converted result.
	if vm.Fatal != nil {
		return Outcome{Err: vm.Fatal, Logs: logs, Metadata: meta}
	}
	if errVal != nil {
		return Outcome{
			Err:      &Diagnostic{Kind: DiagnosticRuntimeError, Message: FormatValReadonly(vm, *errVal)},
			Logs:     logs,
			Metadata: meta,
		}
	}
	return Outcome{
		Value:    ValueToData(vm, res),
		Logs:     logs,
		Metadata: meta,
	}
}
