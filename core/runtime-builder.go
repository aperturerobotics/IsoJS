package core

// RuntimeBuilder constructs and configures a Runtime for compiling or executing scripts.
type RuntimeBuilder struct {
	engine       Engine
	translate    Translate
	limits       Limits
	programLines *ProgramLineRange
	globalFuncs  []func(*Run) []NamedGlobal
	extensions   []Extension
}

// WithEngine sets a custom Engine on the RuntimeBuilder.
func (r *RuntimeBuilder) WithEngine(engine Engine) *RuntimeBuilder {
	if engine != nil {
		r.engine = engine
	}
	return r
}

// WithTranslate configures host-boundary value translation.
func (r *RuntimeBuilder) WithTranslate(t Translate) *RuntimeBuilder {
	r.translate = t
	return r
}

// WithLimits sets per-run execution limits.
func (r *RuntimeBuilder) WithLimits(l Limits) *RuntimeBuilder {
	r.limits = l
	return r
}

// WithProgramLines restricts reported error lines to [first, last] (1-based, inclusive).
func (r *RuntimeBuilder) WithProgramLines(first, last uint32) *RuntimeBuilder {
	r.programLines = &ProgramLineRange{First: first, Last: last}
	return r
}

// WithGlobals registers a factory producing globals for each run.
func (r *RuntimeBuilder) WithGlobals(fn func(*Run) []NamedGlobal) *RuntimeBuilder {
	if fn != nil {
		r.globalFuncs = append(r.globalFuncs, fn)
	}
	return r
}

// WithExtension attaches an Extension to the runtime.
func (r *RuntimeBuilder) WithExtension(ext Extension) *RuntimeBuilder {
	if ext != nil {
		r.extensions = append(r.extensions, ext)
	}
	return r
}

// Compile compiles a program source string.
func (r *RuntimeBuilder) Compile(source string) (Compiled, *Diagnostic) {
	// Enforce the source size cap, then compile and attach the owning engine.
	if diag := r.limits.checkSource(source, "<program>"); diag != nil {
		return Compiled{}, diag
	}
	compiled, diag := r.engine.Compile(source)
	if diag != nil {
		return Compiled{}, diag
	}
	compiled.Engine = r.engine
	return compiled, nil
}

// CompileModule compiles a named module source string.
func (r *RuntimeBuilder) CompileModule(source string, name string) (CompiledModule, *Diagnostic) {
	// Enforce the source size cap, then compile and attach the owning engine.
	if diag := r.limits.checkSource(source, name); diag != nil {
		return CompiledModule{}, diag
	}
	mod, diag := r.engine.CompileModule(source, name)
	if diag != nil {
		return CompiledModule{}, diag
	}
	mod.Engine = r.engine
	return mod, nil
}

// Execute runs a compiled program with the configured globals, limits, and extensions.
func (r *RuntimeBuilder) Execute(compiled Compiled) Outcome {
	// Pick the engine and collect the globals of the extensions and global
	// functions.
	engine := compiled.Engine
	if engine == nil {
		engine = r.engine
	}
	run := &Run{}
	var globals []NamedGlobal
	for _, ext := range r.extensions {
		globals = append(globals, ext.ExtensionGlobals(run)...)
	}
	for _, fn := range r.globalFuncs {
		globals = append(globals, fn(run)...)
	}
	return engine.Execute(compiled, ExecuteConfig{
		Translate:    r.translate,
		Limits:       r.limits,
		ProgramLines: r.programLines,
		Globals:      globals,
		Extensions:   r.extensions,
	})
}
