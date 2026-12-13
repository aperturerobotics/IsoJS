package modules

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
)

type mapLoader struct {
	mu       sync.Mutex
	modules  map[string]*LoadedModule
	compiled map[ModuleKey]bool
}

var (
	_ ModuleLoader      = (*mapLoader)(nil)
	_ ContextLoader     = (*mapLoader)(nil)
	_ KindAwareCompiled = (*mapLoader)(nil)
)

func (l *mapLoader) Load(referrer *string, specifier string) (*LoadedModule, error) {
	return l.LoadWithContext(referrer, specifier, &LoadContext{kind: ImportKindJS})
}

func (l *mapLoader) LoadWithContext(_ *string, specifier string, ctx *LoadContext) (*LoadedModule, error) {
	// Return the pre-populated module from the map or an error if absent.
	l.mu.Lock()
	defer l.mu.Unlock()
	mod, ok := l.modules[specifier]
	if !ok {
		return nil, fmt.Errorf("module %q not found", specifier)
	}
	ctx.MarkKindAware()
	if ctx.Kind() == ImportKindJSON && mod.Kind == LoadedCompiled {
		ctx.MarkCachedJSON()
	}
	copied := *mod
	return &copied, nil
}

func (l *mapLoader) OnCompiled(id string, module CompiledModule, hasTLA bool) {
	l.OnCompiledWithKind(ImportKindJS, id, module, hasTLA)
}

func (l *mapLoader) OnCompiledWithKind(kind ImportKind, id string, _ CompiledModule, _ bool) {
	// Record each compiled (id, kind) callback for verification.
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.compiled == nil {
		l.compiled = make(map[ModuleKey]bool)
	}
	l.compiled[ModuleKey{ID: id, Kind: kind}] = true
}

func TestPrepareEntryGraphParallelWavesAndTLAPropagation(t *testing.T) {
	// Build a graph with >=4 imports in wave 1 (parallel path) and transitive TLA + JSON + value.
	loader := &mapLoader{
		modules: map[string]*LoadedModule{
			"./a.js":    {Kind: LoadedSource, ID: "a.js", Code: "import './leaf.js';\nexport const a = 1;"},
			"./b.js":    {Kind: LoadedSource, ID: "b.js", Code: "export const b = 2;"},
			"./c.js":    {Kind: LoadedSource, ID: "c.js", Code: "export const c = 3;"},
			"./d.js":    {Kind: LoadedSource, ID: "d.js", Code: "export const d = 4;"},
			"./leaf.js": {Kind: LoadedSource, ID: "leaf.js", Code: "export const v = await Promise.resolve(42);"},
			"./cfg.json": {
				Kind: LoadedSource,
				ID:   "cfg.json",
				Code: "{\"name\":\"demo\",\"sep\":\"\u2028\u2029\"}",
			},
			"host:val": {Kind: LoadedValue, ID: "host:val", Value: HostValue{Kind: HostNumber, Num: 99}},
		},
	}
	entry := strings.Join([]string{
		"import './a.js';",
		"import './b.js';",
		"import './c.js';",
		"import './d.js';",
		"import cfg from './cfg.json' with { type: 'json' };",
		"import val from 'host:val';",
	}, "\n")

	cfg := ForModules(nil, nil, nil)
	graph, err := PrepareEntryGraph(loader, cfg, entry, "entry.js", false)
	if err != nil {
		t.Fatalf("PrepareEntryGraph failed: %v", err)
	}
	if !graph.RootHasTLA {
		t.Fatal("expected RootHasTLA to be true via ./a.js -> ./leaf.js")
	}
	if !graph.Compiled[ModuleKey{ID: "a.js", Kind: ImportKindJS}].HasTLA {
		t.Fatal("expected a.js to inherit HasTLA from leaf.js")
	}
	if graph.Compiled[ModuleKey{ID: "b.js", Kind: ImportKindJS}].HasTLA {
		t.Fatal("expected b.js to have HasTLA=false")
	}
	jsonMod := graph.Compiled[ModuleKey{ID: "cfg.json", Kind: ImportKindJSON}]
	if jsonMod.Module.Code == "" || strings.Contains(jsonMod.Module.Code, "\u2028") || strings.Contains(jsonMod.Module.Code, "\u2029") {
		t.Fatalf("expected compiled JSON module with escaped line terminators, got %+v", jsonMod.Module)
	}
	if graph.Values["host:val"].Num != 99 {
		t.Fatalf("expected host value 99, got %+v", graph.Values["host:val"])
	}
	if !loader.compiled[ModuleKey{ID: "cfg.json", Kind: ImportKindJSON}] {
		t.Fatal("expected kind-aware OnCompiled callback for JSON module")
	}
}

func TestValidateJSONSourceEdgeCases(t *testing.T) {
	// Valid RFC 8259 inputs should pass.
	validCases := []string{
		"null",
		"true",
		"false",
		"-0",
		"123.45e-6",
		"{\"a\":[1,2,{\"b\":\"hello\\n\\u0041\"}]}",
		"[]",
		"{}",
	}
	for _, tc := range validCases {
		if err := ValidateJSONSource(tc, "ok.json"); err != nil {
			t.Fatalf("expected valid JSON for %q, got %v", tc, err)
		}
	}

	// Invalid JSON inputs should report parse errors with accurate line/column.
	invalidCases := []string{
		"",
		"{\"a\": 1,}",
		"[1, 2",
		"01",
		"1.",
		"1e",
		"\"unterminated",
		"\"bad\\xescape\"",
		"\"bad\\u123\"",
		"\"ctrl\x01char\"",
		"true false",
		strings.Repeat("[", maxJSONDepth+1) + strings.Repeat("]", maxJSONDepth+1),
	}
	for _, tc := range invalidCases {
		err := ValidateJSONSource(tc, "bad.json")
		if err == nil || err.Kind != ModuleErrorParse || err.Diag == nil || err.Diag.Location == nil {
			t.Fatalf("expected ModuleErrorParse with location for %q, got %+v", tc, err)
		}
	}

	// UTF-16 column after astral emoji (2 UTF-16 code units).
	err := ValidateJSONSource("\"😀\"!", "emoji.json")
	if err == nil || err.Diag.Location.Line != 1 || err.Diag.Location.Column != 5 {
		t.Fatalf("expected line 1 col 5 after astral emoji, got %+v", err)
	}
}

func TestCompileConfigOverheadLimitAndDynamicRoot(t *testing.T) {
	// A module right at MaxSourceBytes must still compile even after lowering adds a prologue.
	code := "export const x = 1;"
	limit := len(code)
	cfg := ForModules(&Limits{MaxSourceBytes: limit}, nil, nil)
	graph, err := PrepareDynamicRoot(nil, cfg, "dyn.js", code, false)
	if err != nil {
		t.Fatalf("PrepareDynamicRoot failed at exact source limit: %v", err)
	}
	if !graph.HasRootID || graph.RootID != "dyn.js" || graph.EntryLowered != nil {
		t.Fatalf("unexpected dynamic root graph: %+v", graph)
	}
	if _, err := PrepareDynamicRoot(nil, cfg, "big.js", code+" ", false); err == nil {
		t.Fatal("expected source exceeding MaxSourceBytes to fail")
	}
}

func TestJSONStringLiteralAndScannerErrors(t *testing.T) {
	// Exercise every escape branch in jsonStringLiteral including line separators and control bytes.
	raw := "a\"b\\c\bd\fe\nf\rg\th\x01\u2028\u2029"
	lit := jsonStringLiteral(raw)
	for _, want := range []string{`\"`, `\\`, `\b`, `\f`, `\n`, `\r`, `\t`, `\u0001`, `\u2028`, `\u2029`} {
		if !strings.Contains(lit, want) {
			t.Fatalf("jsonStringLiteral(%q) = %s, missing %s", raw, lit, want)
		}
	}

	// Cover propertyName, scanLiteral, and scanEscape failure branches in ValidateJSONSource.
	invalid := []string{
		`{123: 1}`,
		`{"a": 1, }`,
		`{"a" 1}`,
		`tru`,
		`fals`,
		`nul`,
		`"\q"`,
		`"\u123"`,
		`"\u123g"`,
	}
	for _, src := range invalid {
		if err := ValidateJSONSource(src, "bad.json"); err == nil {
			t.Fatalf("expected ValidateJSONSource(%q) to fail", src)
		}
	}

	// Cover loadError with and without a referrer.
	ref := "entry.js"
	if e := loadError(nil, "./a.js", "missing"); !strings.Contains(e.Error(), "./a.js") {
		t.Fatalf("unexpected loadError without referrer: %+v", e)
	}
	if e := loadError(&ref, "./a.js", "missing"); !strings.Contains(e.Error(), "entry.js") {
		t.Fatalf("unexpected loadError with referrer: %+v", e)
	}
}

func TestRunIndexedReportsWorkerPanic(t *testing.T) {
	// Verify a panicking worker reports the panic error even when fewer than n results return.
	items := []int{0, 1, 2, 3}
	_, err := runIndexed(items, true, func(i int) (int, *ModuleError) {
		if i == 1 {
			panic("boom")
		}
		return i, nil
	}, compileFailures)
	if err == nil {
		t.Fatal("expected panic error from runIndexed")
	}
	if !strings.Contains(err.Error(), compileFailures.panicked) {
		t.Fatalf("expected panic message %q, got %q", compileFailures.panicked, err.Error())
	}
}

// TestLoweredExpansionLimit checks lowering that grows a module past its raw source by more than the source limit
// plus loweringBaseOverhead is refused, for an imported module and for an entry, while a module whose lowering
// stays within the allowance compiles.
func TestLoweredExpansionLimit(t *testing.T) {
	// Each exported name becomes a property getter many times its size, so a long export list expands far.
	const limit = 20000
	names := make([]string, 2000)
	for i := range names {
		names[i] = "a" + strconv.Itoa(i)
	}
	code := "export{" + strings.Join(names, ",") + "};"
	if len(code) > limit {
		t.Fatalf("test module is %d bytes, over the %d byte limit", len(code), limit)
	}
	want := "Lowered program is larger than " + strconv.Itoa(len(code)+limit+loweringBaseOverhead) + " bytes."

	// A module whose lowering expands past the allowance is refused before compiling.
	cfg := ForModules(&Limits{MaxSourceBytes: limit}, nil, nil)
	_, err := PrepareDynamicRoot(nil, cfg, "wide.js", code, false)
	if err == nil || err.Kind != ModuleErrorParse || err.Message != want {
		t.Fatalf("expanded module: %+v", err)
	}

	// So is an entry.
	_, err = New(NewMemoryLoader()).WithLimits(Limits{MaxSourceBytes: limit}).PrepareEntry(code, "entry.js", false)
	if err == nil || err.Kind != ModuleErrorParse || err.Message != want {
		t.Fatalf("expanded entry: %+v", err)
	}

	// A short export list stays within the allowance.
	if err := cfg.checkLoweredLimit(strings.Repeat("x", 100+limit+loweringBaseOverhead), 100, "ok.js"); err != nil {
		t.Fatalf("lowering at the allowance: %+v", err)
	}
}
