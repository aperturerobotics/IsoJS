package modules

// The module system: a loader, the compiled modules and values found so far, and the host global the module
// runtime resolves ids through.

import (
	_ "embed"
	"errors"
	"strconv"
	"strings"
	"sync"
)

// All returns the canonical list of standard library module specifiers.
func All() []Specifier {
	return []Specifier{
		{Name: "std:fetch", Global: "fetch"},
		{Name: "std:crypto", Global: "crypto"},
		{Name: "std:env", Global: "env"},
		{Name: "std:fs", Global: "fs"},
		{Name: "std:process", Global: "process"},
		{Name: "std:time", Global: "time"},
		{Name: "std:zip", Global: "zip"},
	}
}

// hostGlobalName is the host global the module runtime resolves ids through.
const hostGlobalName = "__ps_mod_host"

// bootModuleName is the name the module runtime's JavaScript half is compiled under.
const bootModuleName = "std:modules"

// syntaxErrorPrefix starts the message of a parse error the module runtime reports as a SyntaxError.
const syntaxErrorPrefix = "SyntaxError: "

// Descriptor kinds the lookup host function answers with.
const (
	lookupFallthrough = 0
	lookupCompiled    = 1
	lookupValue       = 2
	lookupSyntax      = 3
)

// Modules is the module system of a runtime. Copies of the pointer share the cache, so an embedder prepares a
// program on one and runs it on the runtime that has another. It is safe for concurrent use.
type Modules struct {
	inner *modulesInner
}

// modulesInner is the state every user of one module system shares.
type modulesInner struct {
	loader ModuleLoader
	// limits and compileStackBytes are this module system's own configuration; nil takes them from the runtime an
	// entry is prepared with, or from a default runtime. They never change after construction.
	limits            *Limits
	compileStackBytes *int

	mu    sync.RWMutex
	cache moduleCache
}

// moduleCache is what the module system has found so far.
type moduleCache struct {
	// compiled holds the compiled modules by id and kind: the same source may be a JavaScript and a JSON module.
	compiled map[ModuleKey]CachedCompiled
	// values holds the values an EdgeValue names, by id.
	values map[string]HostValue
	// edges holds what each (referrer, specifier, kind) resolved to.
	edges map[EdgeKey]ResolvedEdge
}

// newModuleCache returns an empty cache.
func newModuleCache() moduleCache {
	return moduleCache{
		compiled: make(map[ModuleKey]CachedCompiled),
		values:   make(map[string]HostValue),
		edges:    make(map[EdgeKey]ResolvedEdge),
	}
}

// New returns a module system over a loader.
func New(loader ModuleLoader) *Modules {
	return FromArc(loader)
}

// FromArc returns a module system over a loader the embedder already shares.
func FromArc(loader ModuleLoader) *Modules {
	return withInner(loader, nil, nil)
}

// withInner returns a module system with a fresh cache and the given configuration.
func withInner(loader ModuleLoader, limits *Limits, compileStackBytes *int) *Modules {
	return &Modules{inner: &modulesInner{
		loader:            loader,
		limits:            limits,
		compileStackBytes: compileStackBytes,
		cache:             newModuleCache(),
	}}
}

// WithLimits returns a module system whose modules compile under limits, including MaxSourceBytes, which then
// bounds each module's raw source before it is parsed. The result starts with an empty cache; the receiver is not
// changed. It panics under the same conditions as Runtime.WithLimits.
func (m *Modules) WithLimits(limits Limits) *Modules {
	_ = NewRuntime().WithLimits(limits)
	copied := limits
	return withInner(m.inner.loader, &copied, m.inner.compileStackBytes)
}

// WithCompileStackBytes returns a module system whose modules compile with a native stack of bytes. The result
// starts with an empty cache; the receiver is not changed.
func (m *Modules) WithCompileStackBytes(bytes int) *Modules {
	copied := bytes
	return withInner(m.inner.loader, m.inner.limits, &copied)
}

// Precompile lowers and compiles one module on its own, without resolving its imports. Its HasTLA is what the
// source has itself.
func Precompile(code, name string, typescript bool) (*PrecompiledModule, *ModuleError) {
	return PrecompileWithTLA(code, name, typescript, false)
}

// PrecompileWithTLA is Precompile with the module's top-level await forced on when forceTLA is set: a loader may
// know it from elsewhere, as for a module whose import of an async module was already lowered.
func PrecompileWithTLA(code, name string, typescript, forceTLA bool) (*PrecompiledModule, *ModuleError) {
	// Refuse an oversized source before lowering parses it, under the default module limits.
	config := ForModules(nil, nil, nil)
	if err := config.checkSourceLimit(code, name); err != nil {
		return nil, err
	}

	// Analyze and lower the module with its effective top-level await.
	analysis, err := analyzeModule(code, name, typescript)
	if err != nil {
		return nil, err
	}
	hasTLA := analysis.LocalHasTLA || forceTLA
	lowered, err := lowerModule(code, name, typescript, LowerKind{HasTLA: hasTLA}, func(string) bool { return hasTLA })
	if err != nil {
		return nil, err
	}

	// Compile the lowered code, allowing the bytes lowering added beyond the raw source limit.
	module, err := config.compileLowered(lowered.Code, len(code), name, typescript, lowered.PrologueLines)
	if err != nil {
		return nil, err
	}
	return &PrecompiledModule{
		ID:            name,
		Bytes:         module.ToBytes(),
		Module:        module,
		HasTLA:        hasTLA,
		StaticImports: lowered.StaticImports,
		TypeScript:    typescript,
	}, nil
}

// PrepareEntry discovers, compiles and caches everything an entry imports, and lowers the entry itself, under
// this module system's own limits and compile stack budget.
func (m *Modules) PrepareEntry(code, name string, typescript bool) (*PreparedEntry, *ModuleError) {
	return m.prepareEntry(nil, code, name, typescript)
}

// PrepareEntryWith is PrepareEntry compiling every module with rt, so its limits and compile stack budget bound
// each module as they bound the entry. A configuration set on this module system takes precedence over rt's.
func (m *Modules) PrepareEntryWith(rt *Runtime, code, name string, typescript bool) (*PreparedEntry, *ModuleError) {
	return m.prepareEntry(rt, code, name, typescript)
}

// prepareEntry builds the entry's graph, merges it into the cache and returns the prepared entry.
func (m *Modules) prepareEntry(rt *Runtime, code, name string, typescript bool) (*PreparedEntry, *ModuleError) {
	// Resolve and compile the entry's static dependency graph outside the cache lock.
	inner := m.inner
	inner.distrustLoaderCache()
	config := ForModules(inner.limits, inner.compileStackBytes, rt)
	resolved, err := PrepareEntryGraph(inner.loader, config, code, name, typescript)
	if err != nil {
		return nil, err
	}

	// Merge the compiled graph into the shared cache and return the prepared entry.
	if resolved.EntryLowered == nil {
		return nil, internalError("the module graph of " + strconv.Quote(name) + " has no lowered entry")
	}
	entry := resolved.EntryLowered
	inner.merge(resolved, nil, ResolvedEdge{}, true)
	return &PreparedEntry{
		name:          name,
		code:          entry.Code,
		lineOffset:    entry.PrologueLines,
		typescript:    typescript,
		hasTLA:        resolved.RootHasTLA,
		StaticImports: entry.StaticImports,
		LoadedCount:   resolved.LoadedCount,
	}, nil
}

// PrepareModule prepares a synchronous module for a synchronous evaluation: its imports are cached, and what it
// returns is its exports. A module with top-level await cannot be evaluated synchronously, so it is refused.
func (m *Modules) PrepareModule(code, name string, typescript bool) (CompiledModule, *ModuleError) {
	// Prepare the program as an entry, and refuse it when it awaits at its top
	// level.
	entry, err := m.PrepareEntry(code, name, typescript)
	if err != nil {
		return CompiledModule{}, err
	}
	if entry.hasTLA {
		return CompiledModule{}, internalError(
			"module " + strconv.Quote(name) + " uses top-level await and cannot be prepared for a synchronous evaluation")
	}
	config := ForModules(m.inner.limits, m.inner.compileStackBytes, nil)
	return config.compileLowered(entry.code, len(code), name, typescript, entry.lineOffset)
}

// CompileEntry prepares and compiles an entry program.
func (m *Modules) CompileEntry(rt *Runtime, code, name string, typescript bool) (Compiled, *Diagnostic) {
	entry, err := m.PrepareEntryWith(rt, code, name, typescript)
	if err != nil {
		diag := err.IntoDiagnostic()
		return Compiled{}, &diag
	}
	return entry.Compile(rt)
}

// Run prepares, compiles and runs an entry program.
func (m *Modules) Run(rt *Runtime, code, name string, typescript bool) Outcome {
	return m.RunWith(rt, code, name, typescript, ProgramOptions{})
}

// RunWith is Run with the run's own program options; typescript is applied to them.
func (m *Modules) RunWith(rt *Runtime, code, name string, typescript bool, opts ProgramOptions) Outcome {
	// Prepare and compile the entry, reporting either failure as the run's
	// diagnostic.
	entry, err := m.PrepareEntryWith(rt, code, name, typescript)
	if err != nil {
		diag := err.IntoDiagnostic()
		return Outcome{Diagnostic: &diag}
	}
	compiled, diag := entry.Compile(rt)
	if diag != nil {
		return Outcome{Diagnostic: diag}
	}
	opts.TypeScript = typescript
	return rt.ExecuteWith(compiled, opts)
}

// ClearCache forgets every module, value and edge found so far; the loader is kept.
func (m *Modules) ClearCache() {
	m.inner.mu.Lock()
	defer m.inner.mu.Unlock()
	m.inner.cache = newModuleCache()
}

// ScopeID returns a digest of what the loader may reach, when the loader reports one.
func (m *Modules) ScopeID() (string, bool) {
	if scoped, ok := m.inner.loader.(interface{ ScopeID() (string, bool) }); ok {
		return scoped.ScopeID()
	}
	return "", false
}

// Globals returns __ps_mod_host: what the boot module's __ps_mod asks for a specifier, a module's factory and a
// host value. Each call takes the cache lock only for a lookup or an insert, and evaluates modules outside it.
func (m *Modules) Globals() map[string]HostValue {
	// Answer the runtime's lookup of a specifier by resolving its edge and
	// describing it as a host object.
	inner := m.inner
	lookup := func(_ *EvalContext, args []HostValue) (HostValue, error) {
		// Resolve the edge, and report a syntax error in the module as data, not
		// as a failure of the call.
		referrer, specifier, kind := argText(args, 0), argText(args, 1), argKind(args, 2)
		edge, syntax, err := inner.resolveEdge(referrer, specifier, kind)
		if err != nil {
			return HostValue{}, err
		}
		if syntax != nil {
			return hostObject(map[string]HostValue{"k": hostNumber(lookupSyntax), "err": hostString(*syntax)}), nil
		}
		switch edge.Kind {
		case EdgeCompiled:
			return hostObject(map[string]HostValue{
				"k":   hostNumber(lookupCompiled),
				"id":  hostString(edge.ID),
				"tla": {Kind: HostBool, Bool: edge.HasTLA},
			}), nil
		case EdgeValue:
			return hostObject(map[string]HostValue{"k": hostNumber(lookupValue), "id": hostString(edge.ID)}), nil
		default:
			return hostObject(map[string]HostValue{"k": hostNumber(lookupFallthrough)}), nil
		}
	}

	// Evaluate a module that an earlier lookup cached.
	eval := func(ctx *EvalContext, args []HostValue) (HostValue, error) {
		// Read the module id and import kind from the arguments.
		id, kind := argText(args, 0), argKind(args, 1)

		// Copy the module and drop the lock before evaluating: a module's evaluation may import another and come
		// back through this same function.
		inner.mu.RLock()
		cached, ok := inner.cache.compiled[ModuleKey{ID: id, Kind: kind}]
		inner.mu.RUnlock()
		if !ok {
			return HostValue{}, unknownModule(id)
		}
		return ctx.EvalCompiled(cached.Module)
	}

	// Return a host value that an earlier lookup cached.
	value := func(_ *EvalContext, args []HostValue) (HostValue, error) {
		// Read the value id from the argument and look it up under the read lock.
		id := argText(args, 0)
		inner.mu.RLock()
		found, ok := inner.cache.values[id]
		inner.mu.RUnlock()
		if !ok {
			return HostValue{}, unknownModule(id)
		}
		return found, nil
	}

	return map[string]HostValue{
		hostGlobalName: hostObject(map[string]HostValue{
			"lookup": {Kind: HostFunction, Fn: lookup},
			"eval":   {Kind: HostFunction, Fn: eval},
			"value":  {Kind: HostFunction, Fn: value},
		}),
	}
}

// runtimeSource is the module runtime's JavaScript half, which installs __ps_mod.
//
//go:embed runtime.js
var runtimeSource string

// bootModule compiles the module runtime once for the process and returns it, or nil when compilation failed.
var bootModule = sync.OnceValue(func() *CompiledModule {
	module, diag := NewRuntime().CompileModule(runtimeSource, bootModuleName)
	if diag != nil {
		return nil
	}
	return &module
})

// BootModules returns the module runtime, compiled once for the process. A failure would be a bug in this
// package, and leaves the module runtime uninstalled rather than panicking.
func (m *Modules) BootModules() []CompiledModule {
	boot := bootModule()
	if boot == nil {
		return nil
	}
	return []CompiledModule{*boot}
}

// merge takes a resolved graph in, replacing what was cached for the same ids and edges. When rootKey is
// non-nil, rootEdge is recorded under the same lock. The lock is taken only here, never across a loader call.
func (in *modulesInner) merge(resolved *ResolvedGraph, rootKey *EdgeKey, rootEdge ResolvedEdge, refreshEdges bool) {
	// Acquire the write lock once to merge all graph outputs atomically.
	in.mu.Lock()
	defer in.mu.Unlock()

	// Merge compiled modules, host values, and resolved edges.
	if refreshEdges {
		clear(in.cache.edges)
	}
	for key, compiled := range resolved.Compiled {
		in.cache.compiled[key] = compiled
	}
	for id, value := range resolved.Values {
		in.cache.values[id] = value
	}
	for key, edge := range resolved.Edges {
		in.cache.edges[key] = edge
	}
	if rootKey != nil {
		in.cache.edges[*rootKey] = rootEdge
	}
}

// distrustLoaderCache clears the loader's compilation cache when this module system has its own limits: a module
// the loader cached was compiled under whatever configuration prepared it, and handing it back as compiled would
// skip the source limit this module system enforces on every module.
func (in *modulesInner) distrustLoaderCache() {
	if in.limits == nil {
		return
	}
	if clearer, ok := in.loader.(cacheClearer); ok {
		clearer.ClearCache()
	}
}

// cacheCompiledEdge stores a compiled module and its resolved edge under one lock acquisition.
func (in *modulesInner) cacheCompiledEdge(key EdgeKey, id string, kind ImportKind, module CompiledModule, hasTLA bool) ResolvedEdge {
	// Record both the compiled module and the edge together to avoid locking twice.
	edge := ResolvedEdge{Kind: EdgeCompiled, ID: id, HasTLA: hasTLA}
	in.mu.Lock()
	in.cache.compiled[ModuleKey{ID: id, Kind: kind}] = CachedCompiled{Module: module, HasTLA: hasTLA}
	in.cache.edges[key] = edge
	in.mu.Unlock()
	return edge
}

// resolveEdge resolves one import, from the cache when it can and otherwise by loading it and, for source, its
// whole graph. It returns the edge, or the message of a syntax error the runtime reports as a SyntaxError, or an
// error. No lock is held while the loader or the graph runs.
func (in *modulesInner) resolveEdge(referrer, specifier string, kind ImportKind) (ResolvedEdge, *string, error) {
	// Return immediately on an edge cache hit.
	key := EdgeKey{Referrer: referrer, Specifier: specifier, Kind: kind}
	in.mu.RLock()
	cached, ok := in.cache.edges[key]
	in.mu.RUnlock()
	if ok {
		return cached, nil, nil
	}

	// Ask the loader outside the cache lock.
	var from *string
	if referrer != "" {
		from = &referrer
	}
	outcome := loadWithKind(in.loader, from, specifier, kind)
	if outcome.err != nil {
		return ResolvedEdge{}, nil, errors.New(outcome.err.Error())
	}
	loaded := outcome.loaded

	// Hand a JSON import to the JSON resolver.
	if kind == ImportKindJSON {
		return in.resolveJSONEdge(key, specifier, outcome)
	}

	// Cache and return the resolved JavaScript edge under a single write lock.
	switch {
	case loaded == nil:
		edge := ResolvedEdge{Kind: EdgeFallthrough}
		in.mu.Lock()
		in.cache.edges[key] = edge
		in.mu.Unlock()
		return edge, nil, nil
	case loaded.Kind == LoadedValue:
		edge := ResolvedEdge{Kind: EdgeValue, ID: loaded.ID}
		in.mu.Lock()
		in.cache.values[loaded.ID] = loaded.Value
		in.cache.edges[key] = edge
		in.mu.Unlock()
		return edge, nil, nil
	case loaded.Kind == LoadedCompiled:
		return in.cacheCompiledEdge(key, loaded.ID, ImportKindJS, loaded.Module, loaded.HasTLA), nil, nil
	default:
		config := ForModules(in.limits, in.compileStackBytes, nil)
		resolved, err := PrepareDynamicRoot(in.loader, config, loaded.ID, loaded.Code, loaded.TypeScript)
		if err != nil {
			syntax, failure := resolveModuleError(err)
			return ResolvedEdge{}, syntax, failure
		}
		rootID := loaded.ID
		if resolved.HasRootID {
			rootID = resolved.RootID
		}
		edge := ResolvedEdge{Kind: EdgeCompiled, ID: rootID, HasTLA: resolved.RootHasTLA}
		in.merge(resolved, &key, edge, false)
		return edge, nil, nil
	}
}

// resolveJSONEdge validates, compiles and caches a JSON import under a single cache lock.
func (in *modulesInner) resolveJSONEdge(key EdgeKey, specifier string, outcome loadOutcome) (ResolvedEdge, *string, error) {
	loaded := outcome.loaded
	switch {
	case loaded == nil:
		return ResolvedEdge{}, nil, errors.New("Cannot import host module \"" + specifier + "\" as JSON.")
	case loaded.Kind == LoadedValue:
		return ResolvedEdge{}, nil, errors.New("Cannot import host value module \"" + loaded.ID + "\" as JSON.")
	case loaded.Kind == LoadedCompiled && !outcome.cachedJSON:
		return ResolvedEdge{}, nil, errors.New("Cannot import precompiled module \"" + loaded.ID + "\" as JSON.")
	case loaded.Kind == LoadedCompiled:
		return in.cacheCompiledEdge(key, loaded.ID, ImportKindJSON, loaded.Module, false), nil, nil
	default:
		config := ForModules(in.limits, in.compileStackBytes, nil)
		module, err := ValidateAndCompileJSON(config, loaded.ID, loaded.Code)
		if err != nil {
			syntax, failure := resolveModuleError(err)
			return ResolvedEdge{}, syntax, failure
		}
		if outcome.kindAware {
			onCompiledWithKind(in.loader, ImportKindJSON, loaded.ID, module, false)
		}
		return in.cacheCompiledEdge(key, loaded.ID, ImportKindJSON, module, false), nil, nil
	}
}

// resolveModuleError turns a module error into what a runtime lookup reports: a parse error keeps the first
// line of its message, without the "SyntaxError: " prefix, for the runtime to throw as a SyntaxError; everything
// else is a load or compile failure.
func resolveModuleError(err *ModuleError) (*string, error) {
	if err.Kind == ModuleErrorParse && err.Diag != nil {
		if rest, ok := strings.CutPrefix(err.Diag.Message, syntaxErrorPrefix); ok {
			if line, _, found := strings.Cut(rest, "\n"); found {
				rest = line
			}
			return &rest, nil
		}
	}
	return nil, errors.New(err.Error())
}

// unknownModule is the error for an id the cache does not hold.
func unknownModule(id string) error {
	return errors.New("Unknown module \"" + id + "\".")
}

// argText returns argument i as text, or the empty string when it is missing or not a string.
func argText(args []HostValue, i int) string {
	if i < len(args) && args[i].Kind == HostString {
		return args[i].Str
	}
	return ""
}

// argKind returns argument i as an import kind: JSON for "json", JavaScript otherwise.
func argKind(args []HostValue, i int) ImportKind {
	if argText(args, i) == importKindLabelJSON {
		return ImportKindJSON
	}
	return ImportKindJS
}

// hostObject, hostNumber and hostString build host values.
func hostObject(fields map[string]HostValue) HostValue {
	return HostValue{Kind: HostObject, Object: fields}
}

func hostNumber(n float64) HostValue {
	return HostValue{Kind: HostNumber, Num: n}
}

func hostString(s string) HostValue {
	return HostValue{Kind: HostString, Str: s}
}
