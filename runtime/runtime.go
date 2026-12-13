package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
)

const unmeasuredHeapBytes uint64 = math.MaxUint64

// TranslateFunctions controls how program functions inside host-call arguments are handled.
type TranslateFunctions uint8

const (
	// TranslateFunctionsError rejects a program function with an error.
	TranslateFunctionsError TranslateFunctions = iota
	// TranslateFunctionsDrop drops a program function from the arguments.
	TranslateFunctionsDrop
	// TranslateFunctionsMark replaces a program function with a marker.
	TranslateFunctionsMark
	// TranslateFunctionsSource replaces a program function with its source text.
	TranslateFunctionsSource
)

// TranslatePromises controls how program promises inside host-call arguments are handled.
type TranslatePromises uint8

const (
	// TranslatePromisesError rejects a program promise with an error.
	TranslatePromisesError TranslatePromises = iota
	// TranslatePromisesAwait awaits a program promise before the call.
	TranslatePromisesAwait
)

type globalsSource struct {
	direct func(*Run) []GlobalEntry
	ext    Extension
}

type moduleSource struct {
	isDirect bool
	aliases  []ModuleAlias
}

type setup struct {
	globalsSources    []globalsSource
	moduleSources     []moduleSource
	modules           []ModuleAlias
	bootModules       []CompiledModule
	scopeIDs          []string
	limits            Limits
	translate         Translate
	programLines      *[2]uint32
	locale            LocaleProvider
	clock             ClockProvider
	random            RandomProvider
	measureHeap       bool
	offload           bool
	compileStackBytes int
}

func defaultSetup() *setup {
	return &setup{
		offload:           true,
		compileStackBytes: DefaultCompileStackBytes,
	}
}

func (s *setup) clone() *setup {
	// Shallow-copy scalar fields and clone slices for copy-on-write builder updates.
	cp := *s
	cp.globalsSources = slices.Clone(s.globalsSources)
	cp.moduleSources = slices.Clone(s.moduleSources)
	cp.modules = slices.Clone(s.modules)
	cp.bootModules = slices.Clone(s.bootModules)
	cp.scopeIDs = slices.Clone(s.scopeIDs)
	if s.programLines != nil {
		pl := *s.programLines
		cp.programLines = &pl
	}
	return &cp
}

func (s *setup) rebuildModules() {
	// Deduplicate module aliases in registration order (later entries win) in O(n).
	var out []ModuleAlias
	index := make(map[string]int)
	for _, src := range s.moduleSources {
		for _, alias := range src.aliases {
			if pos, exists := index[alias.Specifier]; exists {
				out[pos].Global = alias.Global
			} else {
				index[alias.Specifier] = len(out)
				out = append(out, alias)
			}
		}
	}
	s.modules = out
}

func (s *setup) globalsFor(run *Run) []GlobalEntry {
	// Fast path for 0 or 1 source; otherwise merge in registration order in O(n).
	switch len(s.globalsSources) {
	case 0:
		return nil
	case 1:
		src := s.globalsSources[0]
		if src.direct != nil {
			return src.direct(run)
		}
		return src.ext.Globals(run)
	}
	var out []GlobalEntry
	index := make(map[string]int)
	for _, src := range s.globalsSources {
		var entries []GlobalEntry
		if src.direct != nil {
			entries = src.direct(run)
		} else {
			entries = src.ext.Globals(run)
		}
		for _, entry := range entries {
			if pos, exists := index[entry.Name]; exists {
				out[pos].Value = entry.Value
			} else {
				index[entry.Name] = len(out)
				out = append(out, entry)
			}
		}
	}
	return out
}

func (s *setup) hostsID() string {
	return strings.Join(s.scopeIDs, "|")
}

// Runtime holds immutable configuration shared across runs. Builder methods
// return a new Runtime without mutating the receiver.
type Runtime struct {
	cfg *setup
}

// Make constructs a new Runtime with default settings.
func Make() Runtime {
	return Runtime{cfg: defaultSetup()}
}

// New constructs a new Runtime with default settings (alias for Make).
func New() Runtime {
	return Make()
}

func (r Runtime) ensured() *setup {
	if r.cfg == nil {
		return defaultSetup()
	}
	return r.cfg
}

// Globals registers a factory producing host globals for each run. A later call
// replaces an earlier direct Globals registration while composing with extensions.
func (r Runtime) Globals(fn func(*Run) []GlobalEntry) Runtime {
	// Replace any previous direct globals source and append the new one.
	cfg := r.ensured().clone()
	filtered := cfg.globalsSources[:0]
	for _, src := range cfg.globalsSources {
		if src.direct == nil {
			filtered = append(filtered, src)
		}
	}
	cfg.globalsSources = append(filtered, globalsSource{direct: fn})
	return Runtime{cfg: cfg}
}

// Modules registers module-specifier aliases to host globals. A later call
// replaces an earlier direct Modules registration while composing with extensions.
func (r Runtime) Modules(aliases []ModuleAlias) Runtime {
	// Replace any previous direct module source and rebuild the flattened table.
	cfg := r.ensured().clone()
	filtered := cfg.moduleSources[:0]
	for _, src := range cfg.moduleSources {
		if !src.isDirect {
			filtered = append(filtered, src)
		}
	}
	cfg.moduleSources = append(filtered, moduleSource{
		isDirect: true,
		aliases:  slices.Clone(aliases),
	})
	cfg.rebuildModules()
	return Runtime{cfg: cfg}
}

// Extension adds an Extension's globals, module aliases, boot modules, and scope ID.
func (r Runtime) Extension(ext Extension) Runtime {
	// Leave the runtime unchanged for a nil extension.
	if ext == nil {
		return r
	}

	// Compose extension contributions in registration order.
	cfg := r.ensured().clone()
	cfg.globalsSources = append(cfg.globalsSources, globalsSource{ext: ext})
	if mods := ext.Modules(); len(mods) > 0 {
		cfg.moduleSources = append(cfg.moduleSources, moduleSource{aliases: slices.Clone(mods)})
		cfg.rebuildModules()
	}
	if boots := ext.BootModules(); len(boots) > 0 {
		cfg.bootModules = append(cfg.bootModules, boots...)
	}
	if scope, ok := ext.ScopeID(); ok {
		cfg.scopeIDs = append(cfg.scopeIDs, scope)
	}
	return Runtime{cfg: cfg}
}

// BootModules appends pre-compiled modules run synchronously before any program.
func (r Runtime) BootModules(modules []CompiledModule) Runtime {
	cfg := r.ensured().clone()
	cfg.bootModules = append(cfg.bootModules, modules...)
	return Runtime{cfg: cfg}
}

// ScopeID appends a canonical capability scope digest folded into snapshot hosts_id.
func (r Runtime) ScopeID(scope string) Runtime {
	cfg := r.ensured().clone()
	cfg.scopeIDs = append(cfg.scopeIDs, scope)
	return Runtime{cfg: cfg}
}

// Limits sets per-run budgets. Panics if limits fail validation.
func (r Runtime) Limits(limits Limits) Runtime {
	if err := limits.Validate(); err != nil {
		panic(err.Error())
	}
	cfg := r.ensured().clone()
	cfg.limits = limits
	return Runtime{cfg: cfg}
}

// Translate sets how host call arguments translate functions and promises.
func (r Runtime) Translate(t Translate) Runtime {
	cfg := r.ensured().clone()
	cfg.translate = t
	return Runtime{cfg: cfg}
}

// ProgramLines marks the 1-based inclusive line range belonging to user code.
func (r Runtime) ProgramLines(first, last uint32) Runtime {
	cfg := r.ensured().clone()
	pl := [2]uint32{first, last}
	cfg.programLines = &pl
	return Runtime{cfg: cfg}
}

// Offload configures whether async runs move long compute stretches to a worker.
func (r Runtime) Offload(offload bool) Runtime {
	cfg := r.ensured().clone()
	cfg.offload = offload
	return Runtime{cfg: cfg}
}

// MeasureHeap enables or disables heap measurement at host waits.
func (r Runtime) MeasureHeap(on bool) Runtime {
	cfg := r.ensured().clone()
	cfg.measureHeap = on
	return Runtime{cfg: cfg}
}

// CompileStackBytes sets the native stack budget for in-place compilation.
func (r Runtime) CompileStackBytes(bytes int) Runtime {
	cfg := r.ensured().clone()
	cfg.compileStackBytes = bytes
	return Runtime{cfg: cfg}
}

// Locale sets the locale provider for locale-sensitive built-ins.
func (r Runtime) Locale(provider LocaleProvider) Runtime {
	cfg := r.ensured().clone()
	cfg.locale = provider
	return Runtime{cfg: cfg}
}

// Clock sets the wall-clock provider for Date and console.time.
func (r Runtime) Clock(provider ClockProvider) Runtime {
	cfg := r.ensured().clone()
	cfg.clock = provider
	return Runtime{cfg: cfg}
}

// Random sets the randomness provider for Math.random and crypto built-ins.
func (r Runtime) Random(provider RandomProvider) Runtime {
	cfg := r.ensured().clone()
	cfg.random = provider
	return Runtime{cfg: cfg}
}

// GlobalsFor instantiates the composed host globals for run.
func (r Runtime) GlobalsFor(run *Run) []GlobalEntry {
	return r.ensured().globalsFor(run)
}

// ModuleAliases returns the flattened module aliases in registration order.
func (r Runtime) ModuleAliases() []ModuleAlias {
	return slices.Clone(r.ensured().modules)
}

// Compile validates and compiles source code with default CompileOptions.
func (r Runtime) Compile(code string) (Compiled, error) {
	return r.CompileWith(code, NewCompileOptions())
}

// CompileWith validates and compiles source code using options.
func (r Runtime) CompileWith(code string, options CompileOptions) (Compiled, error) {
	// Enforce source size limit and non-empty program check.
	cfg := r.ensured()
	if cfg.limits.MaxSourceBytes != nil && uint64(len(code)) > *cfg.limits.MaxSourceBytes {
		return Compiled{}, Diagnostic{
			Kind:    DiagnosticExecutionFailure,
			Message: NewHostString("source exceeds max_source_bytes"),
			Line:    1 + options.lineOffset,
		}
	}
	if strings.TrimSpace(code) == "" {
		return Compiled{}, Diagnostic{
			Kind:    DiagnosticSyntax,
			Message: NewHostString("empty program"),
			Line:    1 + options.lineOffset,
		}
	}
	return Compiled{
		Source:     code,
		TypeScript: options.typescript,
		LineOffset: options.lineOffset,
	}, nil
}

// CompileModule validates and compiles a named module with default CompileOptions.
func (r Runtime) CompileModule(source, name string) (CompiledModule, error) {
	return r.CompileModuleWith(source, name, NewCompileOptions())
}

// CompileModuleWith validates and compiles a named module using options.
func (r Runtime) CompileModuleWith(source, name string, options CompileOptions) (CompiledModule, error) {
	cfg := r.ensured()
	if cfg.limits.MaxSourceBytes != nil && uint64(len(source)) > *cfg.limits.MaxSourceBytes {
		return CompiledModule{}, Diagnostic{
			Kind:    DiagnosticExecutionFailure,
			Message: NewHostString("module source exceeds max_source_bytes"),
			Line:    1 + options.lineOffset,
		}
	}
	return CompiledModule{
		Name:       name,
		Source:     source,
		TypeScript: options.typescript,
		LineOffset: options.lineOffset,
	}, nil
}

// Program prepares code for execution under this Runtime without running it yet.
func (r Runtime) Program(code string, options ProgramOptions) *Program {
	return &Program{
		rt:      r,
		source:  code,
		options: options,
		run:     NewRun(options.runID, NullData()),
	}
}

// Execute runs code synchronously with default ProgramOptions.
func (r Runtime) Execute(code string) Outcome {
	return r.ExecuteWith(code, NewProgramOptions())
}

// ExecuteWith runs code synchronously with the given ProgramOptions.
func (r Runtime) ExecuteWith(code string, options ProgramOptions) Outcome {
	return r.Program(code, options).Run()
}

// ExecuteAsync runs code with context cancellation support.
func (r Runtime) ExecuteAsync(ctx context.Context, code string, options ProgramOptions) (Outcome, error) {
	return r.Program(code, options).RunAsync(ctx)
}

// Session starts a session by running code's top level and returning the session
// alongside the top-level Outcome.
func (r Runtime) Session(code string, options ProgramOptions) (*Session, Outcome) {
	out := r.ExecuteWith(code, options)
	sess := &Session{
		rt:     r,
		run:    NewRun(options.runID, out.Metadata),
		source: code,
		failed: out.Err,
	}
	return sess, out
}

// RestoreSession restores a Session from a Snapshot, verifying its hosts_id matches.
func (r Runtime) RestoreSession(state Snapshot) (*Session, error) {
	if err := r.verifySnapshot(state); err != nil {
		return nil, err
	}
	return &Session{
		rt:     r,
		run:    NewRun(state.RunID, NullData()),
		source: state.Source,
	}, nil
}

// LiveSession starts a synchronous live session, returning a Diagnostic on failure.
func (r Runtime) LiveSession(code string, options ProgramOptions) (*LiveSession, error) {
	out := r.ExecuteWith(code, options)
	if out.Err != nil {
		return nil, *out.Err
	}
	return &LiveSession{
		rt:     r,
		run:    NewRun(options.runID, out.Metadata),
		source: code,
	}, nil
}

// Resume prepares a Program from a saved Snapshot.
func (r Runtime) Resume(state Snapshot) (*Program, error) {
	if err := r.verifySnapshot(state); err != nil {
		return nil, err
	}
	return r.Program(state.Source, NewProgramOptions().RunID(state.RunID)), nil
}

// ResumeBytes deserializes a JSON-encoded Snapshot and resumes it.
func (r Runtime) ResumeBytes(data []byte) (*Program, error) {
	var state Snapshot
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, SnapshotError{Reason: fmt.Sprintf("malformed snapshot: %v", err)}
	}
	return r.Resume(state)
}

func (r Runtime) verifySnapshot(state Snapshot) error {
	if state.Version != 1 {
		return SnapshotError{Reason: fmt.Sprintf("unsupported snapshot version %d", state.Version)}
	}
	if state.HostsID != r.ensured().hostsID() {
		return SnapshotError{Reason: "snapshot hosts_id does not match runtime scope"}
	}
	return nil
}
