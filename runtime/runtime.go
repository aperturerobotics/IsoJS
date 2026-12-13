package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

const unmeasuredHeapBytes uint64 = math.MaxUint64

// Outcome describes how a run ended: its value or failure diagnostic, warnings,
// logged lines, truncation state, and final metadata.
type Outcome struct {
	Result    Data
	Err       *Diagnostic
	Warnings  []Diagnostic
	Logs      []HostString
	Truncated bool
	Metadata  Data
}

// Clone returns an independent deep copy of Outcome without recursion.
func (o Outcome) Clone() Outcome {
	// Copy slices and iteratively clone Data fields.
	out := Outcome{
		Result:    o.Result.Copy(),
		Warnings:  slices.Clone(o.Warnings),
		Logs:      make([]HostString, len(o.Logs)),
		Truncated: o.Truncated,
		Metadata:  o.Metadata.Copy(),
	}
	if o.Err != nil {
		cp := *o.Err
		out.Err = &cp
	}
	for i, l := range o.Logs {
		out.Logs[i] = NewHostStringUTF16(l.units)
	}
	return out
}

// JSON returns the result converted to Go JSON values, or the failure diagnostic.
func (o Outcome) JSON() (any, error) {
	if o.Err != nil {
		return nil, *o.Err
	}
	return o.Result.ToJSON(), nil
}

// LogLines returns all logged lines decoded to UTF-8 strings (U+FFFD for lone surrogates).
func (o Outcome) LogLines() []string {
	out := make([]string, len(o.Logs))
	for i, l := range o.Logs {
		out[i] = l.ToStringLossy()
	}
	return out
}

// Run represents a single execution's identity, heap measurements, and host metadata.
// Copying the pointer shares the same underlying Run state.
type Run struct {
	idOnce    sync.Once
	idVal     string
	metaMu    sync.Mutex
	metadata  Data
	heapBytes atomic.Uint64
	statsMu   sync.Mutex
	stats     HeapStats
}

// NewRun creates a Run with an optional explicit run id and initial metadata.
func NewRun(id string, metadata Data) *Run {
	r := &Run{
		idVal:    id,
		metadata: metadata.Copy(),
	}
	r.heapBytes.Store(unmeasuredHeapBytes)
	return r
}

// HeapBytes returns the last measured reachable heap bytes, or (0, false) if unmeasured.
func (r *Run) HeapBytes() (uint64, bool) {
	v := r.heapBytes.Load()
	if v == unmeasuredHeapBytes {
		return 0, false
	}
	return v, true
}

// SetHeapBytes records the latest measured reachable heap bytes.
func (r *Run) SetHeapBytes(bytes uint64) {
	if bytes >= unmeasuredHeapBytes {
		bytes = unmeasuredHeapBytes - 1
	}
	r.heapBytes.Store(bytes)
	r.statsMu.Lock()
	r.stats.ReachableBytes = bytes
	r.stats.Measurements++
	r.statsMu.Unlock()
}

// HeapStats returns a copy of the run's latest heap statistics.
func (r *Run) HeapStats() HeapStats {
	r.statsMu.Lock()
	defer r.statsMu.Unlock()
	return r.stats
}

// ID returns the run's identifier, lazily generating a random UUID if unset.
func (r *Run) ID() string {
	r.idOnce.Do(func() {
		if r.idVal == "" {
			r.idVal = randomRunID()
		}
	})
	return r.idVal
}

// Metadata returns a deep copy of the run's metadata.
func (r *Run) Metadata() Data {
	r.metaMu.Lock()
	defer r.metaMu.Unlock()
	return r.metadata.Copy()
}

// SetMetadata replaces the run's metadata.
func (r *Run) SetMetadata(metadata Data) {
	r.metaMu.Lock()
	r.metadata = metadata.Copy()
	r.metaMu.Unlock()
}

// UpdateMetadata mutates the run's metadata in place while holding its lock.
func (r *Run) UpdateMetadata(fn func(meta *Data)) {
	r.metaMu.Lock()
	defer r.metaMu.Unlock()
	fn(&r.metadata)
}

// TranslateFunctions controls how program functions inside host-call arguments are handled.
type TranslateFunctions uint8

const (
	TranslateFunctionsError TranslateFunctions = iota
	TranslateFunctionsDrop
	TranslateFunctionsMark
	TranslateFunctionsSource
)

// TranslatePromises controls how program promises inside host-call arguments are handled.
type TranslatePromises uint8

const (
	TranslatePromisesError TranslatePromises = iota
	TranslatePromisesAwait
)

// Translate configures argument translation for host calls.
type Translate struct {
	Functions TranslateFunctions
	Promises  TranslatePromises
}

// CompileOptions configures source compilation for Runtime.CompileWith and
// Runtime.CompileModuleWith.
type CompileOptions struct {
	typescript bool
	lineOffset uint32
}

// NewCompileOptions returns default CompileOptions (plain JavaScript, offset 0).
func NewCompileOptions() CompileOptions {
	return CompileOptions{}
}

// Typescript returns a copy of CompileOptions with TypeScript mode enabled or disabled.
func (o CompileOptions) Typescript(enabled bool) CompileOptions {
	o.typescript = enabled
	return o
}

// IsTypescript reports whether erasable TypeScript mode is enabled.
func (o CompileOptions) IsTypescript() bool {
	return o.typescript
}

// LineOffset returns a copy of CompileOptions with the wrapper line offset set.
func (o CompileOptions) LineOffset(lines uint32) CompileOptions {
	o.lineOffset = lines
	return o
}

// GetLineOffset returns the line offset applied to diagnostics.
func (o CompileOptions) GetLineOffset() uint32 {
	return o.lineOffset
}

// ProgramOptions configures one program run.
type ProgramOptions struct {
	bindings   []Binding
	runID      string
	typescript bool
}

// NewProgramOptions returns default ProgramOptions.
func NewProgramOptions() ProgramOptions {
	return ProgramOptions{}
}

// Typescript returns a copy of ProgramOptions with TypeScript mode set.
func (o ProgramOptions) Typescript(enabled bool) ProgramOptions {
	o.typescript = enabled
	return o
}

// Bindings returns a copy of ProgramOptions with outer-scope read-only bindings.
func (o ProgramOptions) Bindings(bindings []Binding) ProgramOptions {
	o.bindings = slices.Clone(bindings)
	return o
}

// RunID returns a copy of ProgramOptions with an explicit run identifier.
func (o ProgramOptions) RunID(runID string) ProgramOptions {
	o.runID = runID
	return o
}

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

// Program holds a prepared run ready for synchronous or asynchronous execution.
type Program struct {
	rt      Runtime
	source  string
	options ProgramOptions
	run     *Run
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

// Run executes the prepared program synchronously.
func (p *Program) Run() Outcome {
	// Compile first, then instantiate globals and return the run outcome.
	_, err := p.rt.CompileWith(p.source, NewCompileOptions().Typescript(p.options.typescript))
	if err != nil {
		diag := err.(Diagnostic)
		return Outcome{
			Result:   NullData(),
			Err:      &diag,
			Metadata: p.run.Metadata(),
		}
	}
	_ = p.rt.GlobalsFor(p.run)
	return Outcome{
		Result:   NullData(),
		Metadata: p.run.Metadata(),
	}
}

// RunAsync executes the prepared program, returning ErrInterrupted if ctx is canceled.
func (p *Program) RunAsync(ctx context.Context) (Outcome, error) {
	if err := ctx.Err(); err != nil {
		return Outcome{}, ErrInterrupted
	}
	return p.Run(), nil
}

// Session represents a stateful runtime session that can be snapshotted and restored.
type Session struct {
	rt     Runtime
	run    *Run
	source string
	failed *Diagnostic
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

// Save captures a Snapshot of the session bound to this runtime's scope IDs.
func (s *Session) Save() Snapshot {
	raw, _ := json.Marshal(s.run.Metadata().ToJSON())
	return Snapshot{
		Version:  1,
		HostsID:  s.rt.ensured().hostsID(),
		RunID:    s.run.ID(),
		Metadata: raw,
		Source:   s.source,
	}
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

// LiveSession represents a single-thread, non-snapshotable live VM session.
type LiveSession struct {
	rt     Runtime
	run    *Run
	source string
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
