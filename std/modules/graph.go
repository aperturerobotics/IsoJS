package modules

// Static discovery of a module graph: every module a program imports, whether it has top-level await, and the
// compiled modules each one becomes.
//
// The work is a breadth-first walk of the import graph, one wave at a time. A wave's loads and parses run on
// parallel goroutines when there are enough of them to pay for the goroutines; small graphs stay on the calling
// goroutine. Top-level await is then propagated backwards through the graph so a module that imports an async one
// is async too, and finally every module that came as source is lowered and compiled, in parallel for a large
// enough graph.

import (
	"fmt"
	"math"
	"runtime"
	"sort"
	"strings"
	"sync/atomic"

	"github.com/aperturerobotics/isojs/compiler"
)

// autoParallelModules is how many modules a wave needs before loading it on goroutines pays for them.
const autoParallelModules = 4

// autoParallelBytes is how many bytes of source need lowering and compiling before goroutines pay for them.
const autoParallelBytes = 16 * 1024

// maxJSONDepth is the maximum nesting depth accepted for a JSON module, matching the VM's JSON.parse limit.
const maxJSONDepth = 512

// CompileConfig is how a graph's modules are compiled: the runtime that carries the compile stack budget and
// limits, and what is known about the raw source limit to enforce before parsing.
//
// A CompileConfig is never modified after ForModules builds it, so one may be shared by every goroutine of a wave.
type CompileConfig struct {
	// base is the runtime modules are compiled with; it carries the compile stack budget and limits.
	base *Runtime
	// sourceLimit is the raw-source byte limit enforced before parsing. It applies only when knownLimits is set.
	sourceLimit int
	// knownLimits are the limits to compile under, when they are known: adding the lowering overhead to them keeps
	// a module right at the limit accepted. It is nil for a caller-supplied runtime without configured limits,
	// whose own limit, raised or lowered, is then the only authority, so no source is refused before parsing on
	// a guess.
	knownLimits *Limits
}

// ForModules returns the config for a graph compiled on behalf of a module system, optionally configured with
// limits and a compile stack budget, and optionally with the embedder's runtime whose limits and stack budget
// then apply.
func ForModules(limits *Limits, compileStackBytes *int, rt *Runtime) *CompileConfig {
	base := NewRuntime()
	if rt != nil {
		copied := *rt
		base = &copied
	}
	if compileStackBytes != nil {
		base = base.WithCompileStackBytes(*compileStackBytes)
	}

	switch {
	case limits != nil:
		known := *limits
		return &CompileConfig{base: base.WithLimits(known), sourceLimit: known.sourceLimit(), knownLimits: &known}
	case rt == nil:
		// The default runtime's own limit is what compiling enforces anyway, so it is known here and can refuse a
		// huge source before parsing it.
		return &CompileConfig{base: base, sourceLimit: DefaultMaxSourceBytes, knownLimits: &Limits{}}
	default:
		return &CompileConfig{base: base}
	}
}

// checkSourceLimit refuses a source over the known raw-source limit before it is parsed, as compiling would
// after: parsing costs memory and time by a source's size, so an oversized one should not reach the parser.
func (c *CompileConfig) checkSourceLimit(code, name string) *ModuleError {
	if c.knownLimits == nil {
		return nil
	}
	cerr := compiler.CheckSourceSize(code, c.sourceLimit)
	if cerr == nil {
		return nil
	}
	return &ModuleError{
		Kind: ModuleErrorCompile,
		Name: name,
		Diag: &Diagnostic{Kind: DiagnosticCompile, Message: cerr.Message},
	}
}

// loweringBaseOverhead is the fixed byte allowance, on top of the raw source limit, for what lowering adds to a
// module (factory prologue, import loads, export getters): enough for a normal module right at the limit, while
// bounding pathological expansion.
const loweringBaseOverhead = 4096

// checkLoweredLimit refuses lowered code that grew past its raw source by more than the source limit plus
// loweringBaseOverhead. Without a known limit there is nothing to bound it by, so it passes.
func (c *CompileConfig) checkLoweredLimit(lowered string, rawLen int, name string) *ModuleError {
	// Pass anything within the allowance.
	if c.knownLimits == nil {
		return nil
	}
	maxOverhead := saturatingAdd(c.sourceLimit, loweringBaseOverhead)
	if len(lowered)-rawLen <= maxOverhead {
		return nil
	}

	// Report the largest lowered size the raw source could have had.
	reason := fmt.Sprintf("Lowered program is larger than %d bytes.", saturatingAdd(rawLen, maxOverhead))
	return &ModuleError{
		Kind:    ModuleErrorParse,
		Name:    name,
		Message: reason,
		Diag:    &Diagnostic{Kind: DiagnosticParse, Message: reason},
	}
}

// compileLowered compiles lowered code whose raw source already passed checkSourceLimit.
//
// Lowering wraps a module in a factory, so its output is larger than its source: a module right at the limit
// would then be refused for bytes lowering added, not for its own size. The limit handed to the compiler carries
// that overhead up to the source limit plus loweringBaseOverhead (see checkLoweredLimit), so the boundary stays
// where the raw source put it while pathological expansion is refused.
func (c *CompileConfig) compileLowered(
	lowered string,
	rawLen int,
	name string,
	typescript bool,
	lineOffset uint32,
) (CompiledModule, *ModuleError) {
	// Refuse lowering that expanded past its allowance before compiling it.
	if err := c.checkLoweredLimit(lowered, rawLen, name); err != nil {
		return CompiledModule{}, err
	}
	compiler := c.base
	if c.knownLimits != nil {
		limits := *c.knownLimits
		overhead := max(0, len(lowered)-rawLen)
		limits.MaxSourceBytes = saturatingAdd(c.sourceLimit, overhead)
		compiler = c.base.WithLimits(limits)
	}

	// Compile the lowered code with the adjusted limits and wrap a diagnostic as a
	// compile error.
	options := CompileOptions{TypeScript: typescript, LineOffset: lineOffset}
	module, diag := compiler.CompileModuleWith(lowered, name, options)
	if diag != nil {
		return CompiledModule{}, &ModuleError{Kind: ModuleErrorCompile, Name: name, Diag: diag}
	}
	return module, nil
}

// saturatingAdd adds two non-negative ints, stopping at the largest int instead of overflowing.
func saturatingAdd(a, b int) int {
	if a > math.MaxInt-b {
		return math.MaxInt
	}
	return a + b
}

// EdgeKind classifies what an import specifier resolved to.
type EdgeKind uint8

const (
	// EdgeFallthrough is a specifier the loader does not know: the host's own require answers it.
	EdgeFallthrough EdgeKind = iota
	// EdgeCompiled is a compiled module, by id, with its effective top-level await.
	EdgeCompiled
	// EdgeValue is a namespace over a value the host holds, by id.
	EdgeValue
)

// sourceSpec is a JavaScript or TypeScript module waiting to be lowered and compiled.
type sourceSpec struct {
	code       string
	typescript bool
}

// jsonSourceSpec is a JSON module's text waiting to be compiled, with whether the loader asked to be told of the
// compilation.
type jsonSourceSpec struct {
	code      string
	kindAware bool
}

// compileItem is a module waiting to be compiled, lowered first when it is JavaScript.
type compileItem struct {
	kind ImportKind
	id   string
	// js describes a JavaScript item, with hasTLA its effective top-level await.
	js     sourceSpec
	hasTLA bool
	// json describes a JSON item.
	json jsonSourceSpec
}

// key returns the id and kind the item compiles to.
func (item compileItem) key() ModuleKey {
	return ModuleKey{ID: item.id, Kind: item.kind}
}

// codeLen returns the raw source length, for deciding whether goroutines pay for the work.
func (item compileItem) codeLen() int {
	if item.kind == ImportKindJSON {
		return len(item.json.code)
	}
	return len(item.js.code)
}

// keyedModule is a compiled module with the id and kind it is cached under.
type keyedModule struct {
	key    ModuleKey
	module CompiledModule
}

// loadedEdgeKind classifies what the loader gave for one edge, before the graph takes it in.
type loadedEdgeKind uint8

const (
	loadedEdgeFallthrough loadedEdgeKind = iota
	loadedEdgeCompiled
	loadedEdgeValue
	loadedEdgeSource
	loadedEdgeJSONSource
)

// loadedEdge is what the loader gave for one edge: the module's id, and for source its static imports and local
// top-level await.
type loadedEdge struct {
	kind     loadedEdgeKind
	id       string
	children []StaticImport
	hasTLA   bool
	module   CompiledModule
	value    HostValue
	js       sourceSpec
	json     jsonSourceSpec
}

// discovery is everything the walk of a graph has found so far.
type discovery struct {
	compiled    map[ModuleKey]CachedCompiled
	values      map[string]HostValue
	edges       map[EdgeKey]ResolvedEdge
	sources     map[string]sourceSpec
	jsonSources map[string]jsonSourceSpec
	localTLA    map[string]bool
	nodes       map[ModuleKey]struct{}
}

// newDiscovery returns an empty discovery.
func newDiscovery() *discovery {
	return &discovery{
		compiled:    make(map[ModuleKey]CachedCompiled),
		values:      make(map[string]HostValue),
		edges:       make(map[EdgeKey]ResolvedEdge),
		sources:     make(map[string]sourceSpec),
		jsonSources: make(map[string]jsonSourceSpec),
		localTLA:    make(map[string]bool),
		nodes:       make(map[ModuleKey]struct{}),
	}
}

// addNode records a module of the graph, reporting whether it is new.
func (d *discovery) addNode(key ModuleKey) bool {
	if _, ok := d.nodes[key]; ok {
		return false
	}
	d.nodes[key] = struct{}{}
	return true
}

// PrepareEntryGraph discovers, propagates top-level await through, and compiles the graph of an entry program.
func PrepareEntryGraph(
	loader ModuleLoader,
	config *CompileConfig,
	entryCode string,
	entryName string,
	entryTypeScript bool,
) (*ResolvedGraph, *ModuleError) {
	return build(loader, config, entryName, entryCode, entryTypeScript, false)
}

// PrepareDynamicRoot discovers, propagates top-level await through, and compiles the graph of a module loaded at
// run time.
func PrepareDynamicRoot(
	loader ModuleLoader,
	config *CompileConfig,
	id string,
	code string,
	typescript bool,
) (*ResolvedGraph, *ModuleError) {
	return build(loader, config, id, code, typescript, true)
}

// build walks, propagates and compiles the graph rooted at rootCode. A compiled root is a module of the graph
// itself; otherwise it is an entry, lowered last against what its imports resolved to.
func build(
	loader ModuleLoader,
	config *CompileConfig,
	rootName string,
	rootCode string,
	rootTypeScript bool,
	rootCompiled bool,
) (*ResolvedGraph, *ModuleError) {
	// Refuse an oversized root and analyze it for its static imports.
	if err := config.checkSourceLimit(rootCode, rootName); err != nil {
		return nil, err
	}
	analysis, err := analyzeModule(rootCode, rootName, rootTypeScript)
	if err != nil {
		return nil, err
	}

	// A compiled root is a node like any other; an entry's imports are keyed by the empty referrer.
	state := newDiscovery()
	rootReferrer := ""
	if rootCompiled {
		state.addNode(ModuleKey{ID: rootName, Kind: ImportKindJS})
		state.localTLA[rootName] = analysis.LocalHasTLA
		state.sources[rootName] = sourceSpec{code: rootCode, typescript: rootTypeScript}
		rootReferrer = rootName
	}
	if err := state.discover(loader, config, rootReferrer, analysis.StaticImports); err != nil {
		return nil, err
	}

	// Transitive top-level await: what imports an async module is async too, and so is what imports that.
	effective := propagate(state.edges, state.nodes, state.localTLA)
	state.applyEffective(effective)
	rootHasTLA := state.rootHasTLA(rootName, rootReferrer, rootCompiled, analysis.LocalHasTLA, effective)
	if err := state.compileAll(loader, config, effective); err != nil {
		return nil, err
	}

	// Gather the discovered modules into the graph, which for a compiled root is
	// done once the root's id is set.
	graph := &ResolvedGraph{
		Compiled:    state.compiled,
		Values:      state.values,
		Edges:       state.edges,
		RootHasTLA:  rootHasTLA,
		LoadedCount: len(state.compiled) + len(state.values),
	}
	if rootCompiled {
		graph.RootID, graph.HasRootID = rootName, true
		return graph, nil
	}

	// The entry is lowered against the final top-level await of what it imports.
	isTLA := func(specifier string) bool { return depTLA(state.edges, rootReferrer, specifier) }
	lowered, err := lowerModule(rootCode, rootName, rootTypeScript, LowerKind{IsEntry: true}, isTLA)
	if err != nil {
		return nil, err
	}
	if err := config.checkLoweredLimit(lowered.Code, len(rootCode), rootName); err != nil {
		return nil, err
	}
	graph.EntryLowered = &lowered
	return graph, nil
}

// discover walks the graph from the root's static imports one wave at a time, loading each wave together.
func (d *discovery) discover(
	loader ModuleLoader,
	config *CompileConfig,
	rootReferrer string,
	imports []StaticImport,
) *ModuleError {
	frontier := make([]EdgeKey, 0, len(imports))
	for _, imp := range imports {
		frontier = append(frontier, EdgeKey{Referrer: rootReferrer, Specifier: imp.Specifier, Kind: imp.Kind})
	}
	for len(frontier) > 0 {
		pairs := d.pending(frontier)
		frontier = nil
		if len(pairs) == 0 {
			continue
		}

		loaded, err := loadWave(loader, config, pairs)
		if err != nil {
			return err
		}
		for i, key := range pairs {
			frontier = d.take(key, loaded[i], frontier)
		}
	}
	return nil
}

// pending returns the edges of a wave still to load: an edge already resolved, or queued twice, is walked once.
func (d *discovery) pending(wave []EdgeKey) []EdgeKey {
	seen := make(map[EdgeKey]struct{}, len(wave))
	pairs := make([]EdgeKey, 0, len(wave))
	for _, key := range wave {
		if _, resolved := d.edges[key]; resolved {
			continue
		}
		if _, queued := seen[key]; queued {
			continue
		}
		seen[key] = struct{}{}
		pairs = append(pairs, key)
	}
	return pairs
}

// take records what one edge loaded as, appending the imports of a newly found source module to next.
func (d *discovery) take(key EdgeKey, loaded loadedEdge, next []EdgeKey) []EdgeKey {
	edge := ResolvedEdge{Kind: EdgeFallthrough}
	switch loaded.kind {
	case loadedEdgeValue:
		d.values[loaded.id] = loaded.value
		edge = ResolvedEdge{Kind: EdgeValue, ID: loaded.id}
	case loadedEdgeCompiled:
		if d.addNode(ModuleKey{ID: loaded.id, Kind: key.Kind}) {
			d.localTLA[loaded.id] = loaded.hasTLA
			d.compiled[ModuleKey{ID: loaded.id, Kind: key.Kind}] = CachedCompiled{Module: loaded.module, HasTLA: loaded.hasTLA}
		}
		edge = ResolvedEdge{Kind: EdgeCompiled, ID: loaded.id, HasTLA: loaded.hasTLA}
	case loadedEdgeSource:
		// A cycle lands here with the id already a node: it gets the edge, not a second walk of its children.
		if d.addNode(ModuleKey{ID: loaded.id, Kind: ImportKindJS}) {
			d.localTLA[loaded.id] = loaded.hasTLA
			d.sources[loaded.id] = loaded.js
			for _, child := range loaded.children {
				next = append(next, EdgeKey{Referrer: loaded.id, Specifier: child.Specifier, Kind: child.Kind})
			}
		}
		edge = ResolvedEdge{Kind: EdgeCompiled, ID: loaded.id, HasTLA: loaded.hasTLA}
	case loadedEdgeJSONSource:
		if d.addNode(ModuleKey{ID: loaded.id, Kind: ImportKindJSON}) {
			d.jsonSources[loaded.id] = loaded.json
		}
		edge = ResolvedEdge{Kind: EdgeCompiled, ID: loaded.id}
	}
	d.edges[key] = edge
	return next
}

// applyEffective sets every JavaScript edge to a compiled module to that module's effective top-level await.
// Only JavaScript has top-level await, so JSON edges are left as they are.
func (d *discovery) applyEffective(effective map[string]bool) {
	for key, edge := range d.edges {
		if key.Kind != ImportKindJS || edge.Kind != EdgeCompiled {
			continue
		}
		if hasTLA, ok := effective[edge.ID]; ok {
			edge.HasTLA = hasTLA
			d.edges[key] = edge
		}
	}
}

// rootHasTLA reports whether the root is async: a compiled root by its effective top-level await, and an entry by
// its own or that of any JavaScript module it imports.
func (d *discovery) rootHasTLA(
	rootName string,
	rootReferrer string,
	rootCompiled bool,
	rootLocalTLA bool,
	effective map[string]bool,
) bool {
	if rootCompiled {
		if hasTLA, ok := effective[rootName]; ok {
			return hasTLA
		}
		return rootLocalTLA
	}
	if rootLocalTLA {
		return true
	}
	for key, edge := range d.edges {
		if key.Referrer == rootReferrer && key.Kind == ImportKindJS && edge.Kind == EdgeCompiled && edge.HasTLA {
			return true
		}
	}
	return false
}

// compileAll lowers every source module against the final top-level await of what it imports and compiles it,
// compiles every JSON module from its text, and caches the results.
func (d *discovery) compileAll(loader ModuleLoader, config *CompileConfig, effective map[string]bool) *ModuleError {
	// Collect every source and JSON module as one work item and order the items by
	// key so the result is deterministic.
	work := make([]compileItem, 0, len(d.sources)+len(d.jsonSources))
	for id, source := range d.sources {
		work = append(work, compileItem{kind: ImportKindJS, id: id, js: source, hasTLA: effective[id]})
	}
	for id, source := range d.jsonSources {
		work = append(work, compileItem{kind: ImportKindJSON, id: id, json: source})
	}
	sort.Slice(work, func(a, b int) bool { return work[a].key().less(work[b].key()) })

	// Compile the items and cache each result, recording top-level await only for
	// JavaScript modules.
	compiled, err := lowerAndCompile(loader, config, d.edges, work)
	if err != nil {
		return err
	}
	for _, made := range compiled {
		hasTLA := made.key.Kind == ImportKindJS && effective[made.key.ID]
		d.compiled[made.key] = CachedCompiled{Module: made.module, HasTLA: hasTLA}
	}
	return nil
}

// propagate marks every transitive importer of a module with top-level await as having it too, in O(V + E).
func propagate(
	edges map[EdgeKey]ResolvedEdge,
	nodes map[ModuleKey]struct{},
	localTLA map[string]bool,
) map[string]bool {
	// Start from each JavaScript module's own top-level await and index which
	// compiled JavaScript modules import which.
	effective := make(map[string]bool)
	for key := range nodes {
		if key.Kind == ImportKindJS {
			effective[key.ID] = localTLA[key.ID]
		}
	}
	importersOf := make(map[string][]string)
	for key, edge := range edges {
		_, fromJS := effective[key.Referrer]
		_, toJS := effective[edge.ID]
		if key.Kind == ImportKindJS && edge.Kind == EdgeCompiled && fromJS && toJS {
			importersOf[edge.ID] = append(importersOf[edge.ID], key.Referrer)
		}
	}

	// Walk backwards from every module that awaits at its own top level.
	var queue []string
	for id, hasTLA := range effective {
		if hasTLA {
			queue = append(queue, id)
		}
	}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, importer := range importersOf[id] {
			if !effective[importer] {
				effective[importer] = true
				queue = append(queue, importer)
			}
		}
	}
	return effective
}

// depTLA reports whether referrer's import of specifier names a module with top-level await.
func depTLA(edges map[EdgeKey]ResolvedEdge, referrer, specifier string) bool {
	edge, ok := edges[EdgeKey{Referrer: referrer, Specifier: specifier, Kind: ImportKindJS}]
	return ok && edge.Kind == EdgeCompiled && edge.HasTLA
}

// lowerAndCompile lowers and compiles each item, on goroutines when the work is big enough to pay for them, and
// returns one keyed module per item, in order.
func lowerAndCompile(
	loader ModuleLoader,
	config *CompileConfig,
	edges map[EdgeKey]ResolvedEdge,
	work []compileItem,
) ([]keyedModule, *ModuleError) {
	// Return early when there is nothing to compile, and go parallel when the item
	// count or total size is big enough.
	if len(work) == 0 {
		return nil, nil
	}
	totalBytes := 0
	for _, item := range work {
		totalBytes += item.codeLen()
	}
	parallel := len(work) >= autoParallelModules || totalBytes >= autoParallelBytes
	compile := func(item compileItem) (keyedModule, *ModuleError) {
		return compileOne(loader, config, item, edges)
	}
	return runIndexed(work, parallel, compile, compileFailures)
}

// compileOne compiles one item and tells the loader, under the kind it was compiled as, what it became.
func compileOne(
	loader ModuleLoader,
	config *CompileConfig,
	item compileItem,
	edges map[EdgeKey]ResolvedEdge,
) (keyedModule, *ModuleError) {
	// Compile a JSON module, telling the loader about it only when the loader
	// asked for kind-aware caching.
	if item.kind == ImportKindJSON {
		module, err := compileJSONModule(config, item.id, item.json.code)
		if err != nil {
			return keyedModule{}, err
		}
		if item.json.kindAware {
			onCompiledWithKind(loader, ImportKindJSON, item.id, module, false)
		}
		return keyedModule{key: item.key(), module: module}, nil
	}

	// Compile a JavaScript module and tell the loader what it became.
	module, err := compileSource(config, item.id, item.js, item.hasTLA, edges)
	if err != nil {
		return keyedModule{}, err
	}
	onCompiledWithKind(loader, ImportKindJS, item.id, module, item.hasTLA)
	return keyedModule{key: item.key(), module: module}, nil
}

// compileSource lowers a source module against what its imports resolved to and compiles it.
func compileSource(
	config *CompileConfig,
	id string,
	source sourceSpec,
	hasTLA bool,
	edges map[EdgeKey]ResolvedEdge,
) (CompiledModule, *ModuleError) {
	isTLA := func(specifier string) bool { return depTLA(edges, id, specifier) }
	lowered, err := lowerModule(source.code, id, source.typescript, LowerKind{HasTLA: hasTLA}, isTLA)
	if err != nil {
		return CompiledModule{}, err
	}
	return config.compileLowered(lowered.Code, len(source.code), id, source.typescript, lowered.PrologueLines)
}

// ValidateAndCompileJSON validates a JSON module's text and compiles it into a factory with one default export.
func ValidateAndCompileJSON(config *CompileConfig, id, code string) (CompiledModule, *ModuleError) {
	if err := config.checkSourceLimit(code, id); err != nil {
		return CompiledModule{}, err
	}
	if err := ValidateJSONSource(code, id); err != nil {
		return CompiledModule{}, err
	}
	return compileJSONModule(config, id, code)
}

// jsonContainer is an open JSON object or array.
type jsonContainer uint8

const (
	jsonObject jsonContainer = iota
	jsonArray
)

// jsonScanner checks JSON text without building a parse tree or recursing, keeping open containers on a stack.
type jsonScanner struct {
	code  string
	name  string
	pos   int
	stack []jsonContainer
}

// ValidateJSONSource refuses text that is not valid RFC 8259 / ECMA-262 JSON without building a parse tree or
// recursing, naming the exact 1-based line and UTF-16 column where parsing stopped.
func ValidateJSONSource(code, name string) *ModuleError {
	s := &jsonScanner{code: code, name: name}
	for {
		opened, err := s.value()
		if err != nil {
			return err
		}
		if opened {
			continue
		}
		done, err := s.afterValue()
		if err != nil || done {
			return err
		}
	}
}

// fail returns the parse error for reason at a byte offset.
func (s *jsonScanner) fail(offset int, reason string) *ModuleError {
	line, column := lineColumn(s.code, offset)
	message := fmt.Sprintf("SyntaxError: Invalid JSON in \"%s\": %s\n    at %s:%d:%d", s.name, reason, s.name, line, column)
	return &ModuleError{
		Kind:    ModuleErrorParse,
		Name:    s.name,
		Message: reason,
		Diag: &Diagnostic{
			Kind:     DiagnosticParse,
			Message:  message,
			Location: &Location{Line: line, Column: column},
		},
	}
}

// at returns the byte at the scanner's position and whether there is one.
func (s *jsonScanner) at() (byte, bool) {
	if s.pos >= len(s.code) {
		return 0, false
	}
	return s.code[s.pos], true
}

// is reports whether the byte at the scanner's position is want.
func (s *jsonScanner) is(want byte) bool {
	got, ok := s.at()
	return ok && got == want
}

// skipWhitespace moves past JSON whitespace.
func (s *jsonScanner) skipWhitespace() {
	for s.pos < len(s.code) {
		switch s.code[s.pos] {
		case ' ', '\t', '\n', '\r':
			s.pos++
		default:
			return
		}
	}
}

// value scans one value, or opens a non-empty container and reports opened so its first member is scanned next.
func (s *jsonScanner) value() (opened bool, err *ModuleError) {
	s.skipWhitespace()
	b, ok := s.at()
	if !ok {
		return false, s.fail(s.pos, "unexpected end of JSON input")
	}
	switch {
	case b == '{':
		return s.openObject()
	case b == '[':
		return s.openArray()
	case b == '"':
		return false, s.scanString()
	case b == 't' || b == 'f' || b == 'n':
		return false, s.scanLiteral()
	case b == '-' || (b >= '0' && b <= '9'):
		return false, s.scanNumber()
	default:
		return false, s.fail(s.pos, "unexpected token")
	}
}

// openObject scans "{", and either "}" or the first property name and its ":".
func (s *jsonScanner) openObject() (bool, *ModuleError) {
	// Refuse nesting past the limit, then step over the brace and accept an empty
	// object, or else scan the first property name.
	if len(s.stack) >= maxJSONDepth {
		return false, s.fail(s.pos, "JSON nesting depth exceeds maximum")
	}
	s.pos++
	s.skipWhitespace()
	if s.is('}') {
		s.pos++
		return false, nil
	}
	if err := s.propertyName("expected property name or '}' in JSON object"); err != nil {
		return false, err
	}
	s.stack = append(s.stack, jsonObject)
	return true, nil
}

// openArray scans "[", and "]" when the array is empty.
func (s *jsonScanner) openArray() (bool, *ModuleError) {
	// Refuse nesting past the limit, then step over the bracket and accept an
	// empty array.
	if len(s.stack) >= maxJSONDepth {
		return false, s.fail(s.pos, "JSON nesting depth exceeds maximum")
	}
	s.pos++
	s.skipWhitespace()
	if s.is(']') {
		s.pos++
		return false, nil
	}
	s.stack = append(s.stack, jsonArray)
	return true, nil
}

// propertyName scans a property name and the ":" after it, failing with missing when there is no name.
func (s *jsonScanner) propertyName(missing string) *ModuleError {
	// Require a quoted name followed by a colon.
	if !s.is('"') {
		return s.fail(s.pos, missing)
	}
	if err := s.scanString(); err != nil {
		return err
	}
	s.skipWhitespace()
	if !s.is(':') {
		return s.fail(s.pos, "expected ':' after property name in JSON object")
	}
	s.pos++
	return nil
}

// afterValue closes every container a value completes, then scans the "," before the next member. It reports
// done once the top-level value is complete and only whitespace follows.
func (s *jsonScanner) afterValue() (done bool, err *ModuleError) {
	for {
		s.skipWhitespace()
		if len(s.stack) == 0 {
			if s.pos == len(s.code) {
				return true, nil
			}
			return false, s.fail(s.pos, "unexpected non-whitespace character after JSON")
		}
		closer, missing := byte(']'), "expected ',' or ']' after array element"
		if s.stack[len(s.stack)-1] == jsonObject {
			closer, missing = '}', "expected ',' or '}' after object property"
		}

		switch {
		case s.is(closer):
			s.pos++
			s.stack = s.stack[:len(s.stack)-1]
		case s.is(','):
			return false, s.nextMember()
		default:
			return false, s.fail(s.pos, missing)
		}
	}
}

// nextMember scans the "," between members, and for an object the next property name and its ":".
func (s *jsonScanner) nextMember() *ModuleError {
	s.pos++
	if s.stack[len(s.stack)-1] == jsonArray {
		return nil
	}
	s.skipWhitespace()
	return s.propertyName("expected property name after ',' in JSON object")
}

// scanString scans a string whose opening quote is at the scanner's position.
func (s *jsonScanner) scanString() *ModuleError {
	s.pos++
	for s.pos < len(s.code) {
		switch b := s.code[s.pos]; {
		case b == '"':
			s.pos++
			return nil
		case b == '\\':
			if err := s.scanEscape(); err != nil {
				return err
			}
		case b < 0x20:
			return s.fail(s.pos, "unescaped control character in string")
		default:
			s.pos++
		}
	}
	return s.fail(s.pos, "unterminated string")
}

// scanEscape scans an escape sequence whose backslash is at the scanner's position.
func (s *jsonScanner) scanEscape() *ModuleError {
	// Read the escape character: a one-letter escape stands alone, and a unicode
	// escape needs four hex digits.
	s.pos++
	esc, ok := s.at()
	if !ok {
		return s.fail(s.pos, "unterminated escape in string")
	}
	s.pos++
	switch esc {
	case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
		return nil
	case 'u':
		for range 4 {
			b, ok := s.at()
			if !ok || !isHexDigit(b) {
				return s.fail(s.pos, "invalid unicode escape in string")
			}
			s.pos++
		}
		return nil
	default:
		return s.fail(s.pos-1, "invalid escape sequence in string")
	}
}

// scanLiteral scans true, false or null.
func (s *jsonScanner) scanLiteral() *ModuleError {
	for _, literal := range []string{"true", "false", "null"} {
		if strings.HasPrefix(s.code[s.pos:], literal) {
			s.pos += len(literal)
			return nil
		}
	}
	return s.fail(s.pos, "unexpected token")
}

// scanNumber scans a number: an optional minus, an integer part without leading zeros, an optional fraction and
// an optional exponent.
func (s *jsonScanner) scanNumber() *ModuleError {
	// Scan the sign and integer part, which may not have a leading zero, then the
	// optional fraction and exponent.
	if s.is('-') {
		s.pos++
	}
	intStart := s.pos
	s.skipDigits()
	if s.pos == intStart || (s.code[intStart] == '0' && s.pos-intStart > 1) {
		return s.fail(intStart, "invalid number")
	}
	if s.is('.') {
		s.pos++
		if !s.skipDigits() {
			return s.fail(s.pos, "invalid number")
		}
	}
	if s.is('e') || s.is('E') {
		s.pos++
		if s.is('+') || s.is('-') {
			s.pos++
		}
		if !s.skipDigits() {
			return s.fail(s.pos, "invalid number")
		}
	}
	return nil
}

// skipDigits moves past ASCII digits, reporting whether there were any.
func (s *jsonScanner) skipDigits() bool {
	start := s.pos
	for s.pos < len(s.code) && s.code[s.pos] >= '0' && s.code[s.pos] <= '9' {
		s.pos++
	}
	return s.pos > start
}

// isHexDigit reports whether b is an ASCII hexadecimal digit.
func isHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

// compileJSONModule compiles JSON text into the factory the module runtime evaluates: the parsed value as the
// default export.
func compileJSONModule(config *CompileConfig, id, code string) (CompiledModule, *ModuleError) {
	factory := "\"use strict\";return function(__ps_e,__ps_p,__ps_d){const __ps_v=__ps_p(" + jsonStringLiteral(code) +
		");__ps_d(__ps_e,\"default\",{enumerable:true,configurable:false,get(){return __ps_v;}});};"
	return config.compileLowered(factory, len(code), id, false, 0)
}

// jsonStringLiteral encodes text as a JSON string literal: quotes, backslashes and control characters escaped,
// everything else as it is, and the Unicode line terminators escaped too so the factory stays on a single line.
func jsonStringLiteral(text string) string {
	// Escape the text byte by byte, using short escapes where JSON has them and a
	// six-character escape for other control characters.
	const hex = "0123456789abcdef"
	var out strings.Builder
	out.Grow(len(text) + 2)
	out.WriteByte('"')
	for i := 0; i < len(text); i++ {
		switch b := text[i]; b {
		case '"', '\\':
			out.WriteByte('\\')
			out.WriteByte(b)
		case '\b':
			out.WriteString("\\b")
		case '\f':
			out.WriteString("\\f")
		case '\n':
			out.WriteString("\\n")
		case '\r':
			out.WriteString("\\r")
		case '\t':
			out.WriteString("\\t")
		default:
			if b < 0x20 {
				out.WriteString("\\u00")
				out.WriteByte(hex[b>>4])
				out.WriteByte(hex[b&0xf])
				continue
			}
			out.WriteByte(b)
		}
	}
	out.WriteByte('"')
	return strings.NewReplacer("\u2028", "\\u2028", "\u2029", "\\u2029").Replace(out.String())
}

// loadEdge loads one edge: the loader's answer, and for source, its static imports and local top-level await.
func loadEdge(loader ModuleLoader, config *CompileConfig, key EdgeKey) (loadedEdge, *ModuleError) {
	// Pass the referrer as nil for an entry, load through the loader, and hand
	// JSON imports to the JSON path.
	var referrer *string
	if key.Referrer != "" {
		referrer = &key.Referrer
	}
	outcome := loadWithKind(loader, referrer, key.Specifier, key.Kind)
	if outcome.err != nil {
		return loadedEdge{}, loadError(referrer, key.Specifier, outcome.err.Error())
	}
	if key.Kind == ImportKindJSON {
		return loadJSONEdge(config, referrer, key.Specifier, outcome)
	}
	return loadJSEdge(config, outcome.loaded)
}

// loadError returns the error for a load of specifier from referrer that failed with message.
func loadError(referrer *string, specifier, message string) *ModuleError {
	var from *string
	if referrer != nil {
		copied := *referrer
		from = &copied
	}
	return &ModuleError{Kind: ModuleErrorLoad, Referrer: from, Specifier: specifier, Message: message}
}

// loadJSONEdge takes in what the loader gave for a JSON import. Only text, or the loader's own cached compilation
// of JSON text, can be imported as JSON.
func loadJSONEdge(
	config *CompileConfig,
	referrer *string,
	specifier string,
	outcome loadOutcome,
) (loadedEdge, *ModuleError) {
	// Settle the cases where the loader gave no usable text: a host module, a host
	// value and a compilation not cached as JSON are errors, and a cached JSON
	// compilation is used as it is.
	loaded := outcome.loaded
	switch {
	case loaded == nil:
		return loadedEdge{}, loadError(referrer, specifier, fmt.Sprintf("Cannot import host module \"%s\" as JSON.", specifier))
	case loaded.Kind == LoadedValue:
		return loadedEdge{}, loadError(referrer, specifier, fmt.Sprintf("Cannot import host value module \"%s\" as JSON.", loaded.ID))
	case loaded.Kind == LoadedCompiled && !outcome.cachedJSON:
		return loadedEdge{}, loadError(referrer, specifier, fmt.Sprintf("Cannot import precompiled module \"%s\" as JSON.", loaded.ID))
	case loaded.Kind == LoadedCompiled:
		return loadedEdge{kind: loadedEdgeCompiled, id: loaded.ID, module: loaded.Module}, nil
	}

	// Check the size and syntax of the JSON text before keeping it as a source to
	// compile.
	if err := config.checkSourceLimit(loaded.Code, loaded.ID); err != nil {
		return loadedEdge{}, err
	}
	if err := ValidateJSONSource(loaded.Code, loaded.ID); err != nil {
		return loadedEdge{}, err
	}
	source := jsonSourceSpec{code: loaded.Code, kindAware: outcome.kindAware}
	return loadedEdge{kind: loadedEdgeJSONSource, id: loaded.ID, json: source}, nil
}

// loadJSEdge takes in what the loader gave for a JavaScript import, analyzing source for its static imports and
// local top-level await. A specifier the loader does not hold falls through to the host.
func loadJSEdge(config *CompileConfig, loaded *LoadedModule) (loadedEdge, *ModuleError) {
	// Settle the cases that need no analysis: a miss falls through to the host,
	// and a value or a compilation is used as it is.
	switch {
	case loaded == nil:
		return loadedEdge{kind: loadedEdgeFallthrough}, nil
	case loaded.Kind == LoadedValue:
		return loadedEdge{kind: loadedEdgeValue, id: loaded.ID, value: loaded.Value}, nil
	case loaded.Kind == LoadedCompiled:
		return loadedEdge{kind: loadedEdgeCompiled, id: loaded.ID, module: loaded.Module, hasTLA: loaded.HasTLA}, nil
	}

	// Check the size of the source and analyze it for its imports and top-level
	// await.
	if err := config.checkSourceLimit(loaded.Code, loaded.ID); err != nil {
		return loadedEdge{}, err
	}
	analysis, err := analyzeModule(loaded.Code, loaded.ID, loaded.TypeScript)
	if err != nil {
		return loadedEdge{}, err
	}
	return loadedEdge{
		kind:     loadedEdgeSource,
		id:       loaded.ID,
		children: analysis.StaticImports,
		hasTLA:   analysis.LocalHasTLA,
		js:       sourceSpec{code: loaded.Code, typescript: loaded.TypeScript},
	}, nil
}

// loadWave loads and analyzes a wave of edges, on goroutines when the wave is big enough to pay for them.
func loadWave(loader ModuleLoader, config *CompileConfig, pairs []EdgeKey) ([]loadedEdge, *ModuleError) {
	load := func(key EdgeKey) (loadedEdge, *ModuleError) {
		return loadEdge(loader, config, key)
	}
	return runIndexed(pairs, len(pairs) >= autoParallelModules, load, loadFailures)
}

// parallelFailures names what went wrong when work spread over goroutines did not come back whole.
type parallelFailures struct {
	panicked   string
	unfinished string
	lost       string
}

// compileFailures and loadFailures describe failed compiling and loading goroutines.
var (
	compileFailures = parallelFailures{
		panicked:   "a module compilation thread panicked",
		unfinished: "module compilation did not finish",
		lost:       "module compilation lost its place",
	}
	loadFailures = parallelFailures{
		panicked:   "a module loading thread panicked",
		unfinished: "module loading did not finish",
		lost:       "module loading lost its place",
	}
)

// indexedResult is one item's result, with the item's index so results can be put back in order.
type indexedResult[R any] struct {
	index int
	value R
	err   *ModuleError
}

// runIndexed applies work to each item and returns the results in order, stopping at the first error. When
// parallel is set and there is more than one processor, workers share the items through an atomic index.
func runIndexed[T, R any](
	items []T,
	parallel bool,
	work func(T) (R, *ModuleError),
	failures parallelFailures,
) ([]R, *ModuleError) {
	workers := min(availableParallelism(), len(items))
	if !parallel || workers <= 1 {
		results := make([]R, 0, len(items))
		for _, item := range items {
			result, err := work(item)
			if err != nil {
				return nil, err
			}
			results = append(results, result)
		}
		return results, nil
	}
	return collectIndexed(spreadIndexed(items, workers, work, failures), len(items), failures)
}

// spreadIndexed runs work over items on workers goroutines. A goroutine that panics loses what it made and
// reports the panic in its place.
func spreadIndexed[T, R any](
	items []T,
	workers int,
	work func(T) (R, *ModuleError),
	failures parallelFailures,
) []indexedResult[R] {
	// Start workers that take items by an atomic counter, each reporting a panic
	// as an error sorted last.
	var next atomic.Int64
	batches := make(chan []indexedResult[R], workers)
	for range workers {
		go func() {
			var made []indexedResult[R]
			defer func() {
				if recover() != nil {
					made = []indexedResult[R]{{index: math.MaxInt, err: internalError(failures.panicked)}}
				}
				batches <- made
			}()
			for index := int(next.Add(1) - 1); index < len(items); index = int(next.Add(1) - 1) {
				value, err := work(items[index])
				made = append(made, indexedResult[R]{index: index, value: value, err: err})
			}
		}()
	}

	// Gather the batches each worker sent back.
	done := make([]indexedResult[R], 0, len(items))
	for range workers {
		done = append(done, <-batches...)
	}
	return done
}

// collectIndexed puts the results of n items back in order, returning the first error among them.
func collectIndexed[R any](done []indexedResult[R], n int, failures parallelFailures) ([]R, *ModuleError) {
	// Sort the results by item index and, if some are missing, return the first
	// error found among those that came back.
	sort.Slice(done, func(a, b int) bool { return done[a].index < done[b].index })
	if len(done) != n {
		for _, result := range done {
			if result.err != nil {
				return nil, result.err
			}
		}
		return nil, internalError(failures.unfinished)
	}
	results := make([]R, 0, n)
	for _, result := range done {
		if result.err != nil {
			return nil, result.err
		}
		if result.index >= n {
			return nil, internalError(failures.lost)
		}
		results = append(results, result.value)
	}
	return results, nil
}

// internalError returns a failure of the module system itself.
func internalError(message string) *ModuleError {
	return &ModuleError{Kind: ModuleErrorInternal, Message: message}
}

// availableParallelism returns how many goroutines can usefully run at once; WebAssembly runs one.
func availableParallelism() int {
	if runtime.GOARCH == "wasm" {
		return 1
	}
	return max(1, runtime.GOMAXPROCS(0))
}
