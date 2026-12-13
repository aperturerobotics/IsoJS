package modules

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestPrecompileAndDecodeRoundTrip(t *testing.T) {
	// Precompile a TypeScript module with and without forced TLA.
	pc, err := Precompile("import './dep.ts';\nexport const x: number = 42;", "mod.ts", true)
	if err != nil {
		t.Fatalf("Precompile failed: %v", err)
	}
	if pc.ID != "mod.ts" || !pc.TypeScript || pc.HasTLA {
		t.Fatalf("unexpected precompiled metadata: %+v", pc)
	}
	if len(pc.StaticImports) != 1 || pc.StaticImports[0] != "./dep.ts" {
		t.Fatalf("expected static import ./dep.ts, got %v", pc.StaticImports)
	}

	decoded, decErr := DecodeCompiledModule(pc.Bytes)
	if decErr != nil {
		t.Fatalf("DecodeCompiledModule failed: %v", decErr)
	}
	if decoded.Name != "mod.ts" || !decoded.TypeScript || decoded.Code != pc.Module.Code {
		t.Fatalf("decoded module mismatch: %+v", decoded)
	}

	pcTLA, err := PrecompileWithTLA("export const x = 1;", "forced.js", false, true)
	if err != nil {
		t.Fatalf("PrecompileWithTLA failed: %v", err)
	}
	if !pcTLA.HasTLA || !strings.Contains(pcTLA.Module.Code, "async function") {
		t.Fatalf("expected forced TLA async wrapper, got %q", pcTLA.Module.Code)
	}

	if _, decErr := DecodeCompiledModule([]byte("bad")); decErr == nil {
		t.Fatalf("expected decode error for corrupt bytes")
	}
}

func TestPrepareEntryGraphAndTransitiveTLA(t *testing.T) {
	// Build a transitive graph: entry -> ./a.js -> ./b.js (TLA), plus a host value and JSON module.
	loader := NewMemoryLoader().
		InsertSource("./a.js", "import './b.js';\nexport const a = 1;").
		InsertSource("./b.js", "const ready = await Promise.resolve(true);\nexport const b = ready;").
		InsertSource("./cfg.json", "{\"port\": 8080}").
		InsertValue("host:env", HostValue{Kind: HostString, Str: "prod"})

	mods := New(loader)
	entryCode := strings.Join([]string{
		"import './a.js';",
		"import cfg from './cfg.json' with { type: 'json' };",
		"import env from 'host:env';",
		"export const ok = true;",
	}, "\n")

	entry, err := mods.PrepareEntry(entryCode, "entry.js", false)
	if err != nil {
		t.Fatalf("PrepareEntry failed: %v", err)
	}
	if entry.Name() != "entry.js" || entry.IsTypeScript() {
		t.Fatalf("unexpected entry metadata: name=%s ts=%v", entry.Name(), entry.IsTypeScript())
	}
	if !entry.HasTLA() {
		t.Fatalf("expected transitive TLA from ./b.js")
	}
	if entry.LineOffset() == 0 || !strings.Contains(entry.Code(), "__ps_mod.require") {
		t.Fatalf("unexpected lowered entry code: offset=%d code=%s", entry.LineOffset(), entry.Code())
	}
	if entry.LoadedCount != 4 {
		t.Fatalf("expected 4 loaded modules/values, got %d", entry.LoadedCount)
	}
	if entry.ProgramOptions().TypeScript {
		t.Fatalf("expected ProgramOptions.TypeScript=false")
	}

	// PrepareModule must refuse top-level await.
	if _, mErr := mods.PrepareModule(entryCode, "entry.js", false); mErr == nil {
		t.Fatalf("expected PrepareModule to reject TLA module")
	}
}

func TestPrepareModuleSyncAndRunWith(t *testing.T) {
	// Prepare and execute a synchronous TypeScript entry program.
	loader := NewMemoryLoader().
		InsertTS("./util.ts", "export const n: number = 7;")

	var ranTS bool
	rt := NewRuntime().WithExecutor(func(compiled Compiled, opts ProgramOptions) Outcome {
		ranTS = opts.TypeScript
		return Outcome{Value: "executed:" + compiled.Hash}
	})

	mods := FromArc(loader)
	compiledMod, err := mods.PrepareModule("import './util.ts';\nexport const v = 1;", "sync.ts", true)
	if err != nil {
		t.Fatalf("PrepareModule failed: %v", err)
	}
	if compiledMod.Name != "sync.ts" || !compiledMod.TypeScript {
		t.Fatalf("unexpected compiled module: %+v", compiledMod)
	}

	compiledEntry, diag := mods.CompileEntry(rt, "import './util.ts';\nconst x = 1;", "main.ts", true)
	if diag != nil {
		t.Fatalf("CompileEntry failed: %v", diag)
	}
	if !compiledEntry.TypeScript {
		t.Fatalf("expected compiledEntry.TypeScript=true")
	}

	outcome := mods.Run(rt, "import './util.ts';\nconst x = 2;", "main.ts", true)
	if outcome.Diagnostic != nil {
		t.Fatalf("Run failed: %v", outcome.Diagnostic)
	}
	if !ranTS || !strings.HasPrefix(outcome.Value.(string), "executed:") {
		t.Fatalf("unexpected Run outcome: ranTS=%v value=%v", ranTS, outcome.Value)
	}
}

func TestWithLimitsAndCompileStackIsolation(t *testing.T) {
	// Reconfiguring limits isolates the new Modules instance without mutating the original.
	loader := NewMemoryLoader().InsertSource("./big.js", strings.Repeat("a", 128))
	base := New(loader)
	limited := base.WithLimits(Limits{MaxSourceBytes: 32}).WithCompileStackBytes(64 * 1024)

	if _, err := base.PrepareEntry("import './big.js';", "entry.js", false); err != nil {
		t.Fatalf("base should succeed without limits: %v", err)
	}
	if _, err := limited.PrepareEntry("import './big.js';", "entry.js", false); err == nil {
		t.Fatalf("limited should fail when module exceeds MaxSourceBytes")
	} else if err.Diagnostic() == nil || err.IntoDiagnostic().Kind != DiagnosticCompile {
		t.Fatalf("expected compile diagnostic, got %+v", err)
	}
}

func TestHostGlobalsDynamicLookupEvalAndValue(t *testing.T) {
	// Exercise __ps_mod_host.lookup, eval, value, JSON rules, syntax errors, and ClearCache.
	pc, err := Precompile("export const p = 1;", "pre.js", false)
	if err != nil {
		t.Fatalf("Precompile failed: %v", err)
	}
	loader := NewMemoryLoader().
		InsertSource("./dyn.js", "export const d = 10;").
		InsertSource("./bad.js", "// @syntax-error: bad token\nconst x = ;").
		InsertSource("./data.json", "{\"k\": \"v\"}").
		InsertCompiled("pre.js", pc.Module, false).
		InsertValue("host:cfg", HostValue{Kind: HostNumber, Num: 99})

	mods := New(loader)
	globals := mods.Globals()
	hostObj := globals["__ps_mod_host"].Object
	lookup := hostObj["lookup"].Fn
	evalFn := hostObj["eval"].Fn
	valueFn := hostObj["value"].Fn

	// 1. Dynamic JS source lookup and eval.
	res, callErr := lookup(nil, []HostValue{
		{Kind: HostString, Str: ""},
		{Kind: HostString, Str: "./dyn.js"},
		{Kind: HostString, Str: "js"},
	})
	if callErr != nil {
		t.Fatalf("lookup ./dyn.js failed: %v", callErr)
	}
	if res.Object["k"].Num != 1 || res.Object["id"].Str != "./dyn.js" {
		t.Fatalf("unexpected lookup result: %+v", res.Object)
	}

	evalRes, callErr := evalFn(&EvalContext{}, []HostValue{
		{Kind: HostString, Str: "./dyn.js"},
		{Kind: HostString, Str: "js"},
	})
	if callErr != nil || !strings.Contains(evalRes.Str, "const d = 10;") || !strings.Contains(evalRes.Str, "__ps_exports") {
		t.Fatalf("eval ./dyn.js failed: res=%+v err=%v", evalRes, callErr)
	}

	// 2. Host value lookup and value().
	valEdge, callErr := lookup(nil, []HostValue{
		{Kind: HostString, Str: ""},
		{Kind: HostString, Str: "host:cfg"},
		{Kind: HostString, Str: "js"},
	})
	if callErr != nil || valEdge.Object["k"].Num != 2 {
		t.Fatalf("expected value edge k=2, got %+v err=%v", valEdge.Object, callErr)
	}
	gotVal, callErr := valueFn(nil, []HostValue{{Kind: HostString, Str: "host:cfg"}})
	if callErr != nil || gotVal.Num != 99 {
		t.Fatalf("value() mismatch: %+v err=%v", gotVal, callErr)
	}

	// 3. Syntax error returns descriptor k=3 without host error.
	synRes, callErr := lookup(nil, []HostValue{
		{Kind: HostString, Str: ""},
		{Kind: HostString, Str: "./bad.js"},
		{Kind: HostString, Str: "js"},
	})
	if callErr != nil || synRes.Object["k"].Num != 3 || synRes.Object["err"].Str != "bad token" {
		t.Fatalf("expected k=3 syntax descriptor, got %+v err=%v", synRes.Object, callErr)
	}

	// 4. JSON import rules: valid JSON succeeds and caches; value/precompiled/missing fail.
	jsonEdge, callErr := lookup(nil, []HostValue{
		{Kind: HostString, Str: ""},
		{Kind: HostString, Str: "./data.json"},
		{Kind: HostString, Str: "json"},
	})
	if callErr != nil || jsonEdge.Object["k"].Num != 1 {
		t.Fatalf("expected JSON compiled edge, got %+v err=%v", jsonEdge.Object, callErr)
	}
	if _, callErr := lookup(nil, []HostValue{
		{Kind: HostString, Str: ""},
		{Kind: HostString, Str: "host:cfg"},
		{Kind: HostString, Str: "json"},
	}); callErr == nil {
		t.Fatalf("expected host value JSON import to fail")
	}
	if _, callErr := lookup(nil, []HostValue{
		{Kind: HostString, Str: ""},
		{Kind: HostString, Str: "pre.js"},
		{Kind: HostString, Str: "json"},
	}); callErr == nil {
		t.Fatalf("expected non-JSON precompiled module JSON import to fail")
	}

	// 5. ClearCache removes compiled entries so eval reports unknown module.
	mods.ClearCache()
	if _, callErr := evalFn(&EvalContext{}, []HostValue{
		{Kind: HostString, Str: "./dyn.js"},
		{Kind: HostString, Str: "js"},
	}); callErr == nil {
		t.Fatalf("expected Unknown module after ClearCache")
	}

	// 6. BootModules returns the compiled std:modules boot module.
	boots := mods.BootModules()
	if len(boots) != 1 || boots[0].Name != "std:modules" {
		t.Fatalf("unexpected BootModules: %+v", boots)
	}
}

func TestFsLoaderAndCaching(t *testing.T) {
	// Write JS, TS, and JSON files inside a temporary sandbox root and test loading + traversal rejection.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "helper.ts"), []byte("export const n: number = 5;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cfg.json"), []byte("{\"ok\":true}"), 0o600); err != nil {
		t.Fatal(err)
	}

	fsLoader, err := InRoot(dir)
	if err != nil {
		t.Fatalf("InRoot failed: %v", err)
	}
	if fsLoader.BaseDir() == "" {
		t.Fatalf("expected non-empty BaseDir")
	}

	mods := New(fsLoader)
	entry := "import './helper.ts';\nimport './cfg.json' with { type: 'json' };"
	if _, mErr := mods.PrepareEntry(entry, "app.ts", true); mErr != nil {
		t.Fatalf("PrepareEntry with FsLoader failed: %v", mErr)
	}
	if fsLoader.CacheMisses() == 0 {
		t.Fatalf("expected cache misses on initial load")
	}

	// Second preparation should hit FsLoader's compiled cache.
	if _, mErr := mods.PrepareEntry(entry, "app.ts", true); mErr != nil {
		t.Fatalf("second PrepareEntry failed: %v", mErr)
	}
	if fsLoader.CacheHits() == 0 {
		t.Fatalf("expected cache hits on second load")
	}

	// Path traversal outside root must fail.
	if _, mErr := mods.PrepareEntry("import '../escape.js';", "app.ts", true); mErr == nil {
		t.Fatalf("expected traversal outside root to fail")
	}
}

func TestConcurrentDynamicLookups(t *testing.T) {
	// Verify cache locking is race-free under concurrent lookups.
	loader := NewMemoryLoader().
		InsertSource("./a.js", "export const a = 1;").
		InsertSource("./b.js", "export const b = 2;")
	mods := New(loader)
	lookup := mods.Globals()["__ps_mod_host"].Object["lookup"].Fn

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			spec := "./a.js"
			if id%2 == 1 {
				spec = "./b.js"
			}
			if _, err := lookup(nil, []HostValue{
				{Kind: HostString, Str: ""},
				{Kind: HostString, Str: spec},
				{Kind: HostString, Str: "js"},
			}); err != nil {
				t.Errorf("concurrent lookup %s failed: %v", spec, err)
			}
		}(i)
	}
	wg.Wait()
}

// plainLoader is a ModuleLoader that neither sees import kinds nor reports a scope.
type plainLoader struct {
	mu       sync.Mutex
	modules  map[string]*LoadedModule
	failWith error
	compiled []string
}

func (l *plainLoader) Load(_ *string, specifier string) (*LoadedModule, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.failWith != nil {
		return nil, l.failWith
	}
	mod, ok := l.modules[specifier]
	if !ok {
		return nil, nil
	}
	copied := *mod
	return &copied, nil
}

func (l *plainLoader) OnCompiled(id string, _ CompiledModule, _ bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.compiled = append(l.compiled, id)
}

func lookupArgs(referrer, specifier, kind string) []HostValue {
	return []HostValue{
		{Kind: HostString, Str: referrer},
		{Kind: HostString, Str: specifier},
		{Kind: HostString, Str: kind},
	}
}

func hostFns(t *testing.T, mods *Modules) (lookup, eval, value HostFunc) {
	t.Helper()
	host, ok := mods.Globals()["__ps_mod_host"]
	if !ok || host.Kind != HostObject {
		t.Fatalf("expected __ps_mod_host object, got %+v", host)
	}
	for _, name := range []string{"lookup", "eval", "value"} {
		if host.Object[name].Kind != HostFunction || host.Object[name].Fn == nil {
			t.Fatalf("expected %s to be a host function, got %+v", name, host.Object[name])
		}
	}
	return host.Object["lookup"].Fn, host.Object["eval"].Fn, host.Object["value"].Fn
}

func TestRunWithAppliesTypeScriptAndReportsFailures(t *testing.T) {
	loader := NewMemoryLoader().InsertSource("./util.js", "export const n = 1;")
	var seen ProgramOptions
	rt := NewRuntime().WithExecutor(func(_ Compiled, opts ProgramOptions) Outcome {
		seen = opts
		return Outcome{Value: "ok"}
	})
	mods := New(loader)

	// The typescript argument overrides whatever the options carried.
	outcome := mods.RunWith(rt, "import './util.js';\nconst x = 1;", "main.ts", true, ProgramOptions{TypeScript: false})
	if outcome.Diagnostic != nil || outcome.Value != "ok" || !seen.TypeScript {
		t.Fatalf("unexpected RunWith outcome: %+v seen=%+v", outcome, seen)
	}
	outcome = mods.RunWith(rt, "import './util.js';\nconst x = 1;", "main.js", false, ProgramOptions{TypeScript: true})
	if outcome.Diagnostic != nil || seen.TypeScript {
		t.Fatalf("expected TypeScript=false to be applied, got %+v seen=%+v", outcome, seen)
	}

	// A missing import becomes an execution failure diagnostic.
	outcome = mods.Run(rt, "import './missing.js';", "main.js", false)
	if outcome.Diagnostic == nil || outcome.Diagnostic.Kind != DiagnosticExecutionFailure ||
		!strings.Contains(outcome.Diagnostic.Message, "./missing.js") {
		t.Fatalf("expected execution failure for missing import, got %+v", outcome)
	}

	// A parse error keeps its own diagnostic.
	outcome = mods.Run(rt, "// @syntax-error: nope\nconst x = ;", "main.js", false)
	if outcome.Diagnostic == nil || outcome.Diagnostic.Kind != DiagnosticParse {
		t.Fatalf("expected parse diagnostic, got %+v", outcome)
	}

	// A runtime that refuses the lowered entry reports a compile diagnostic, from Run and CompileEntry alike.
	refusing := rt.WithCompiler(func(_ string, name string, _ CompileOptions) error {
		if name == "<entry>" {
			return fmt.Errorf("entry refused")
		}
		return nil
	})
	outcome = mods.Run(refusing, "import './util.js';", "main.js", false)
	if outcome.Diagnostic == nil || outcome.Diagnostic.Kind != DiagnosticCompile || outcome.Diagnostic.Message != "entry refused" {
		t.Fatalf("expected compile diagnostic, got %+v", outcome)
	}
	if _, diag := mods.CompileEntry(refusing, "import './util.js';", "main.js", false); diag == nil || diag.Message != "entry refused" {
		t.Fatalf("expected CompileEntry to report refusal, got %+v", diag)
	}
	if _, diag := mods.CompileEntry(rt, "import './missing.js';", "main.js", false); diag == nil ||
		diag.Kind != DiagnosticExecutionFailure {
		t.Fatalf("expected CompileEntry load failure, got %+v", diag)
	}
}

func TestPrepareEntryWithRuntimeLimitsAndPrecedence(t *testing.T) {
	big := strings.Repeat("// padding\n", 8) + "export const big = 1;"

	// The runtime's own limit bounds every module it compiles.
	rt := NewRuntime().WithLimits(Limits{MaxSourceBytes: 48})
	mods := New(NewMemoryLoader().InsertSource("./big.js", big))
	_, err := mods.PrepareEntryWith(rt, "import './big.js';", "entry.js", false)
	if err == nil || err.Kind != ModuleErrorCompile || err.Name != "./big.js" {
		t.Fatalf("expected compile error from runtime limit, got %+v", err)
	}

	// Without a runtime the default limit applies and the module fits.
	entry, err := New(NewMemoryLoader().InsertSource("./big.js", big)).PrepareEntry("import './big.js';", "entry.js", false)
	if err != nil || entry.LoadedCount != 1 || len(entry.StaticImports) != 1 || entry.StaticImports[0] != "./big.js" {
		t.Fatalf("expected default limits to accept the module, got entry=%+v err=%v", entry, err)
	}

	// The module system's own limits take precedence over the runtime's.
	roomy := New(NewMemoryLoader().InsertSource("./big.js", big)).WithLimits(Limits{MaxSourceBytes: 4096})
	if _, err := roomy.PrepareEntryWith(rt, "import './big.js';", "entry.js", false); err != nil {
		t.Fatalf("expected module system limits to win over runtime limits: %v", err)
	}
	tight := New(NewMemoryLoader().InsertSource("./big.js", big)).WithLimits(Limits{MaxSourceBytes: 16})
	_, err = tight.PrepareEntryWith(NewRuntime(), "import './big.js';", "e.js", false)
	if err == nil || err.Kind != ModuleErrorCompile || err.Diag == nil || err.Diag.Kind != DiagnosticCompile ||
		!strings.Contains(err.Error(), "larger than 16 bytes") {
		t.Fatalf("expected source limit compile error, got %+v", err)
	}

	// An entry over the limit is refused before parsing.
	if _, err := tight.PrepareEntry(strings.Repeat("x", 17), "entry.js", false); err == nil || err.Kind != ModuleErrorCompile {
		t.Fatalf("expected oversized entry to be refused, got %+v", err)
	}
}

func TestWithLimitsPanicsAndDoesNotShareCache(t *testing.T) {
	base := New(NewMemoryLoader().InsertSource("./a.js", "export const a = 1;"))
	func() {
		defer func() {
			if recover() == nil {
				t.Fatalf("expected WithLimits to panic on negative limits")
			}
		}()
		base.WithLimits(Limits{MaxSourceBytes: -1})
	}()

	lookup, evalFn, _ := hostFns(t, base)
	if _, err := lookup(nil, lookupArgs("", "./a.js", "js")); err != nil {
		t.Fatalf("lookup failed: %v", err)
	}
	// A reconfigured copy starts with its own empty cache; the original keeps its own.
	for _, other := range []*Modules{base.WithLimits(Limits{}), base.WithCompileStackBytes(1 << 20)} {
		_, otherEval, _ := hostFns(t, other)
		if _, err := otherEval(nil, []HostValue{{Kind: HostString, Str: "./a.js"}}); err == nil {
			t.Fatalf("expected reconfigured module system to have an empty cache")
		}
	}
	if _, err := evalFn(nil, []HostValue{{Kind: HostString, Str: "./a.js"}}); err != nil {
		t.Fatalf("expected original cache to be intact: %v", err)
	}
	// A copy of the pointer shares the cache.
	shared := *base
	_, sharedEval, _ := hostFns(t, &shared)
	if _, err := sharedEval(nil, []HostValue{{Kind: HostString, Str: "./a.js"}}); err != nil {
		t.Fatalf("expected a shared Modules to see the cache: %v", err)
	}
}

func TestLookupFallthroughCompiledAndErrorEdges(t *testing.T) {
	pc, err := Precompile("export const p = await Promise.resolve(1);", "pre.js", false)
	if err != nil {
		t.Fatalf("Precompile failed: %v", err)
	}
	if !pc.HasTLA {
		t.Fatalf("expected precompiled module to have TLA")
	}
	loader := NewMemoryLoader().
		InsertCompiled("pre.js", pc.Module, pc.HasTLA).
		InsertSource("./bad.json", "{\"a\": 1,}").
		InsertSource("./tla.js", "import './dep.js';\nexport const t = 1;").
		InsertSource("./dep.js", "export const v = await Promise.resolve(2);")
	mods := New(loader)
	lookup, evalFn, valueFn := hostFns(t, mods)

	// A bare specifier the loader does not hold falls through to the host.
	res, callErr := lookup(nil, lookupArgs("", "node:path", "js"))
	if callErr != nil || res.Kind != HostObject || res.Object["k"].Num != 0 || len(res.Object) != 1 {
		t.Fatalf("expected fallthrough k=0, got %+v err=%v", res, callErr)
	}
	// ... but not as JSON.
	if _, callErr := lookup(nil, lookupArgs("", "node:path", "json")); callErr == nil ||
		!strings.Contains(callErr.Error(), "Cannot import host module \"node:path\" as JSON.") {
		t.Fatalf("expected host module JSON refusal, got %v", callErr)
	}

	// A precompiled module resolves as compiled with its TLA flag and is cached for eval.
	res, callErr = lookup(nil, lookupArgs("", "pre.js", "js"))
	if callErr != nil || res.Object["k"].Num != 1 || res.Object["id"].Str != "pre.js" || !res.Object["tla"].Bool {
		t.Fatalf("expected compiled TLA edge, got %+v err=%v", res.Object, callErr)
	}
	evaluated, callErr := evalFn(&EvalContext{EvalCompiledFn: func(mod CompiledModule) (HostValue, error) {
		return HostValue{Kind: HostString, Str: "ran:" + mod.Name}, nil
	}}, []HostValue{{Kind: HostString, Str: "pre.js"}, {Kind: HostString, Str: "js"}})
	if callErr != nil || evaluated.Str != "ran:pre.js" {
		t.Fatalf("expected EvalCompiledFn to run, got %+v err=%v", evaluated, callErr)
	}
	// The module is cached as JavaScript only.
	if _, callErr := evalFn(nil, []HostValue{{Kind: HostString, Str: "pre.js"}, {Kind: HostString, Str: "json"}}); callErr == nil ||
		callErr.Error() != "Unknown module \"pre.js\"." {
		t.Fatalf("expected unknown JSON module, got %v", callErr)
	}

	// Transitive TLA through a dynamic root.
	res, callErr = lookup(nil, lookupArgs("", "./tla.js", "js"))
	if callErr != nil || res.Object["k"].Num != 1 || !res.Object["tla"].Bool {
		t.Fatalf("expected transitive TLA dynamic root, got %+v err=%v", res.Object, callErr)
	}
	// Its import was merged into the cache as an edge of the root.
	res, callErr = lookup(nil, lookupArgs("./tla.js", "./dep.js", "js"))
	if callErr != nil || res.Object["id"].Str != "./dep.js" || !res.Object["tla"].Bool {
		t.Fatalf("expected cached child edge, got %+v err=%v", res.Object, callErr)
	}

	// Invalid JSON becomes a SyntaxError descriptor with the first line of the message.
	res, callErr = lookup(nil, lookupArgs("", "./bad.json", "json"))
	if callErr != nil || res.Object["k"].Num != 3 {
		t.Fatalf("expected k=3 for invalid JSON, got %+v err=%v", res.Object, callErr)
	}
	if msg := res.Object["err"].Str; !strings.HasPrefix(msg, "Invalid JSON in \"./bad.json\": ") || strings.Contains(msg, "\n") {
		t.Fatalf("unexpected JSON syntax message: %q", msg)
	}
	// Failed lookups are not cached as edges.
	if _, callErr := evalFn(nil, []HostValue{{Kind: HostString, Str: "./bad.json"}, {Kind: HostString, Str: "json"}}); callErr == nil {
		t.Fatalf("expected invalid JSON not to be cached")
	}

	// A relative specifier the loader cannot find is an error, not a fallthrough.
	if _, callErr := lookup(nil, lookupArgs("", "./nope.js", "js")); callErr == nil ||
		!strings.Contains(callErr.Error(), "Module not found") {
		t.Fatalf("expected load error, got %v", callErr)
	}
	// Unknown values and modules.
	if _, callErr := valueFn(nil, []HostValue{{Kind: HostString, Str: "host:none"}}); callErr == nil ||
		callErr.Error() != "Unknown module \"host:none\"." {
		t.Fatalf("expected unknown value module, got %v", callErr)
	}
	if _, callErr := valueFn(nil, nil); callErr == nil || callErr.Error() != "Unknown module \"\"." {
		t.Fatalf("expected unknown empty value module, got %v", callErr)
	}
	if _, callErr := evalFn(nil, nil); callErr == nil {
		t.Fatalf("expected eval without arguments to fail")
	}
}

func TestLookupDynamicCompileFailures(t *testing.T) {
	// A dynamic root over the module system's source limit is a failure, not a syntax descriptor.
	loader := NewMemoryLoader().
		InsertSource("./big.js", strings.Repeat("a", 64)).
		InsertSource("./big.json", "\""+strings.Repeat("a", 64)+"\"").
		InsertSource("./child-bad.js", "import './bad.js';").
		InsertSource("./bad.js", "// @syntax-error: inner failure\n")
	mods := New(loader).WithLimits(Limits{MaxSourceBytes: 32})
	lookup, _, _ := hostFns(t, mods)
	if _, callErr := lookup(nil, lookupArgs("", "./big.js", "js")); callErr == nil ||
		!strings.Contains(callErr.Error(), "larger than 32 bytes") {
		t.Fatalf("expected source limit error, got %v", callErr)
	}
	if _, callErr := lookup(nil, lookupArgs("", "./big.json", "json")); callErr == nil ||
		!strings.Contains(callErr.Error(), "larger than 32 bytes") {
		t.Fatalf("expected JSON source limit error, got %v", callErr)
	}
	// A syntax error anywhere in a dynamic root's graph is reported as a syntax descriptor.
	res, callErr := lookup(nil, lookupArgs("", "./child-bad.js", "js"))
	if callErr != nil || res.Object["k"].Num != 3 || res.Object["err"].Str != "inner failure" {
		t.Fatalf("expected k=3 for a child's syntax error, got %+v err=%v", res.Object, callErr)
	}
}

func TestLookupWithPlainLoader(t *testing.T) {
	loader := &plainLoader{modules: map[string]*LoadedModule{
		"src":  {Kind: LoadedSource, ID: "src", Code: "export const s = 1;"},
		"json": {Kind: LoadedSource, ID: "json", Code: "[1, 2, 3]"},
		"val":  {Kind: LoadedValue, ID: "val", Value: HostValue{Kind: HostBool, Bool: true}},
	}}
	mods := New(loader)
	if id, ok := mods.ScopeID(); ok || id != "" {
		t.Fatalf("expected no scope id from a plain loader, got %q %v", id, ok)
	}
	lookup, evalFn, valueFn := hostFns(t, mods)

	res, callErr := lookup(nil, lookupArgs("", "src", "js"))
	if callErr != nil || res.Object["k"].Num != 1 || res.Object["tla"].Bool {
		t.Fatalf("expected compiled edge, got %+v err=%v", res.Object, callErr)
	}
	// A loader that does not see import kinds is told of JavaScript compilations only.
	res, callErr = lookup(nil, lookupArgs("", "json", "json"))
	if callErr != nil || res.Object["k"].Num != 1 || res.Object["id"].Str != "json" {
		t.Fatalf("expected JSON edge, got %+v err=%v", res.Object, callErr)
	}
	if len(loader.compiled) != 1 || loader.compiled[0] != "src" {
		t.Fatalf("expected only the JS compilation to be reported, got %v", loader.compiled)
	}
	got, callErr := evalFn(nil, []HostValue{{Kind: HostString, Str: "json"}, {Kind: HostString, Str: "json"}})
	if callErr != nil || !strings.Contains(got.Str, "[1, 2, 3]") {
		t.Fatalf("expected JSON factory, got %+v err=%v", got, callErr)
	}

	res, callErr = lookup(nil, lookupArgs("", "val", "js"))
	if callErr != nil || res.Object["k"].Num != 2 || res.Object["id"].Str != "val" {
		t.Fatalf("expected value edge, got %+v err=%v", res.Object, callErr)
	}
	if got, callErr := valueFn(nil, []HostValue{{Kind: HostString, Str: "val"}}); callErr != nil || !got.Bool {
		t.Fatalf("expected value true, got %+v err=%v", got, callErr)
	}
	if _, callErr := lookup(nil, lookupArgs("", "val", "json")); callErr == nil ||
		!strings.Contains(callErr.Error(), "Cannot import host value module \"val\" as JSON.") {
		t.Fatalf("expected host value JSON refusal, got %v", callErr)
	}

	// A loader failure is passed through as the lookup's error, and on a cached edge the loader is not asked.
	loader.mu.Lock()
	loader.failWith = fmt.Errorf("disk on fire")
	loader.mu.Unlock()
	if _, callErr := lookup(nil, lookupArgs("", "src", "js")); callErr != nil {
		t.Fatalf("expected cached edge to skip the loader, got %v", callErr)
	}
	if _, callErr := lookup(nil, lookupArgs("", "other", "js")); callErr == nil || callErr.Error() != "disk on fire" {
		t.Fatalf("expected loader error, got %v", callErr)
	}
	// Non-string arguments are read as empty text and JavaScript.
	if _, callErr := lookup(nil, []HostValue{{Kind: HostNumber, Num: 1}}); callErr == nil || callErr.Error() != "disk on fire" {
		t.Fatalf("expected loader to be asked for an empty specifier, got %v", callErr)
	}
}

func TestLookupCachedJSONAndScopeID(t *testing.T) {
	loader := NewMemoryLoader().InsertSource("./data.json", "{\"k\": 1}")
	mods := New(loader)
	if id, ok := mods.ScopeID(); !ok || id == "" || id != loader.Scope() {
		t.Fatalf("expected memory loader scope id, got %q %v", id, ok)
	}
	lookup, evalFn, _ := hostFns(t, mods)
	if res, callErr := lookup(nil, lookupArgs("", "./data.json", "json")); callErr != nil || res.Object["k"].Num != 1 {
		t.Fatalf("expected JSON edge, got %+v err=%v", res.Object, callErr)
	}
	// After the module system forgets it, the loader's cached JSON compilation is accepted.
	mods.ClearCache()
	hits := loader.CacheHits()
	if res, callErr := lookup(nil, lookupArgs("", "./data.json", "json")); callErr != nil || res.Object["k"].Num != 1 {
		t.Fatalf("expected cached JSON edge, got %+v err=%v", res.Object, callErr)
	}
	if loader.CacheHits() != hits+1 {
		t.Fatalf("expected a loader cache hit for JSON, hits=%d before=%d", loader.CacheHits(), hits)
	}
	if _, callErr := evalFn(nil, []HostValue{{Kind: HostString, Str: "./data.json"}, {Kind: HostString, Str: "json"}}); callErr != nil {
		t.Fatalf("expected cached JSON module to be evaluable: %v", callErr)
	}
	// The same source imported as JavaScript is a separate module.
	if _, callErr := evalFn(nil, []HostValue{{Kind: HostString, Str: "./data.json"}, {Kind: HostString, Str: "js"}}); callErr == nil {
		t.Fatalf("expected no JavaScript module for ./data.json")
	}
}

func TestPrepareEntryEdgesRefreshAndEntryMetadata(t *testing.T) {
	loader := NewMemoryLoader().
		InsertSource("./a.js", "export const a = 1;").
		InsertTS("./t.ts", "export const t: number = 2;")
	mods := New(loader)
	lookup, _, _ := hostFns(t, mods)

	// A dynamic edge is dropped when the next entry is prepared; its compiled module is kept.
	if _, err := lookup(nil, lookupArgs("x.js", "./a.js", "js")); err != nil {
		t.Fatalf("lookup failed: %v", err)
	}
	entry, err := mods.PrepareEntry("import { t } from './t.ts';\nexport default t;", "main.ts", true)
	if err != nil {
		t.Fatalf("PrepareEntry failed: %v", err)
	}
	if !entry.IsTypeScript() || entry.HasTLA() || entry.LineOffset() != 1 || !entry.ProgramOptions().TypeScript {
		t.Fatalf("unexpected entry metadata: %+v", entry)
	}
	compiled, diag := entry.Compile(NewRuntime())
	if diag != nil || !compiled.TypeScript || compiled.LineOffset != 1 || compiled.Code != entry.Code() {
		t.Fatalf("unexpected compiled entry: %+v diag=%v", compiled, diag)
	}
	mods.inner.mu.RLock()
	_, edgeKept := mods.inner.cache.edges[EdgeKey{Referrer: "x.js", Specifier: "./a.js", Kind: ImportKindJS}]
	_, moduleKept := mods.inner.cache.compiled[ModuleKey{ID: "./a.js", Kind: ImportKindJS}]
	_, entryEdge := mods.inner.cache.edges[EdgeKey{Specifier: "./t.ts", Kind: ImportKindJS}]
	mods.inner.mu.RUnlock()
	if edgeKept || !moduleKept || !entryEdge {
		t.Fatalf("unexpected cache after PrepareEntry: edgeKept=%v moduleKept=%v entryEdge=%v", edgeKept, moduleKept, entryEdge)
	}

	// An entry without module syntax runs as written.
	plain, err := mods.PrepareEntry("1 + 1", "plain.js", false)
	if err != nil || plain.Code() != "1 + 1" || plain.LineOffset() != 0 || plain.LoadedCount != 0 || len(plain.StaticImports) != 0 {
		t.Fatalf("unexpected plain entry: %+v err=%v", plain, err)
	}

	// PrepareModule's refusal of TLA is an internal error naming the module.
	_, mErr := mods.PrepareModule("await 1;", "async.js", false)
	if mErr == nil || mErr.Kind != ModuleErrorInternal || !strings.Contains(mErr.Error(), "\"async.js\" uses top-level await") {
		t.Fatalf("expected internal TLA refusal, got %+v", mErr)
	}
	if mErr.Diagnostic() != nil || mErr.IntoDiagnostic().Kind != DiagnosticExecutionFailure {
		t.Fatalf("expected internal error to become an execution failure, got %+v", mErr.IntoDiagnostic())
	}
	if _, mErr := mods.PrepareModule("import './gone.js';", "m.js", false); mErr == nil || mErr.Kind != ModuleErrorLoad {
		t.Fatalf("expected load error from PrepareModule, got %+v", mErr)
	}
}

func TestPrecompileErrorsAndBootModulesOnce(t *testing.T) {
	if _, err := Precompile("// @syntax-error: broken\n", "broken.js", false); err == nil || err.Kind != ModuleErrorParse {
		t.Fatalf("expected parse error from Precompile, got %+v", err)
	}
	pc, err := PrecompileWithTLA("export const x = 1;", "plain.js", false, false)
	if err != nil || pc.HasTLA || strings.Contains(pc.Module.Code, "async function") || len(pc.StaticImports) != 0 {
		t.Fatalf("unexpected non-TLA precompile: %+v err=%v", pc, err)
	}
	if pc.Module.LineOffset != 1 || len(pc.Bytes) == 0 {
		t.Fatalf("expected line offset and bytes, got %+v", pc)
	}

	mods := New(NewMemoryLoader())
	first, second := mods.BootModules(), FromArc(NewMemoryLoader()).BootModules()
	if len(first) != 1 || len(second) != 1 || first[0].Code != second[0].Code || !strings.Contains(first[0].Code, "__ps_mod_host") {
		t.Fatalf("expected one shared boot module, got %+v / %+v", first, second)
	}
	if first[0].Code != runtimeSource {
		t.Fatalf("expected boot module to be the embedded runtime source")
	}
}

func TestAllSpecifiers(t *testing.T) {
	// Verify All returns the canonical list of standard library specifiers.
	want := []Specifier{
		{Name: "std:fetch", Global: "fetch"},
		{Name: "std:crypto", Global: "crypto"},
		{Name: "std:env", Global: "env"},
		{Name: "std:fs", Global: "fs"},
		{Name: "std:process", Global: "process"},
		{Name: "std:time", Global: "time"},
		{Name: "std:zip", Global: "zip"},
	}
	got := All()
	if len(got) != len(want) {
		t.Fatalf("All() = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("All()[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestPrecompileWithTLAStaticImport(t *testing.T) {
	// Verify static imports in PrecompileWithTLA reflect the forced TLA setting.
	code := "import { a } from './dep.js';\nexport const x = a;"

	// Without top-level await, the import is loaded synchronously.
	plain, err := PrecompileWithTLA(code, "sync.js", false, false)
	if err != nil {
		t.Fatalf("PrecompileWithTLA failed: %v", err)
	}
	if plain.HasTLA || strings.Contains(plain.Module.Code, "await __ps_mod") {
		t.Fatalf("unexpected awaited import: %q", plain.Module.Code)
	}

	// Forced on, the module and its dependency are both asynchronous, so the import is awaited.
	forced, err := PrecompileWithTLA(code, "forced.js", false, true)
	if err != nil {
		t.Fatalf("PrecompileWithTLA failed: %v", err)
	}
	if !forced.HasTLA || !strings.Contains(forced.Module.Code, "await __ps_mod") {
		t.Fatalf("expected an awaited import: %q", forced.Module.Code)
	}
	for _, pc := range []*PrecompiledModule{plain, forced} {
		if len(pc.StaticImports) != 1 || pc.StaticImports[0] != "./dep.js" {
			t.Fatalf("static imports = %v", pc.StaticImports)
		}
	}
}

func TestImportKindString(t *testing.T) {
	if ImportKindJS.String() != "js" || ImportKindJSON.String() != "json" {
		t.Fatalf("labels = %q, %q", ImportKindJS.String(), ImportKindJSON.String())
	}
}

func TestModuleKeyLess(t *testing.T) {
	js, json := ModuleKey{ID: "m", Kind: ImportKindJS}, ModuleKey{ID: "m", Kind: ImportKindJSON}
	if !js.less(json) || json.less(js) || js.less(js) {
		t.Fatal("keys of one id must order JavaScript before JSON")
	}
	if !(ModuleKey{ID: "a", Kind: ImportKindJSON}).less(js) {
		t.Fatal("keys must order by id first")
	}
}

func TestModuleErrorMessages(t *testing.T) {
	referrer := "./main.js"
	cases := []struct {
		err  *ModuleError
		want string
	}{
		{&ModuleError{Kind: ModuleErrorLoad, Referrer: &referrer, Specifier: "./dep.js", Message: "not found"},
			"Cannot load module \"./dep.js\" from \"./main.js\": not found"},
		{&ModuleError{Kind: ModuleErrorLoad, Specifier: "./dep.js", Message: "not found"},
			"Cannot load module \"./dep.js\": not found"},
		{&ModuleError{Kind: ModuleErrorParse, Name: "bad.js", Message: "unexpected token"},
			"module error in \"bad.js\": unexpected token"},
		{&ModuleError{Kind: ModuleErrorCompile, Name: "big.js", Message: "too large"},
			"module error in \"big.js\": too large"},
	}
	for _, tc := range cases {
		if got := tc.err.Error(); got != tc.want {
			t.Fatalf("Error() = %q, want %q", got, tc.want)
		}
		if tc.err.Diagnostic() != nil {
			t.Fatalf("unexpected diagnostic for %q", tc.want)
		}
	}
}

func TestNilLoader(t *testing.T) {
	// A nil loader holds nothing: a dynamic import falls through to the host.
	lookup, _, _ := hostFns(t, New(nil))
	got, err := lookup(nil, lookupArgs("", "./missing.js", "js"))
	if err != nil {
		t.Fatalf("lookup failed: %v", err)
	}
	if got.Kind != HostObject || got.Object["k"].Num != lookupFallthrough {
		t.Fatalf("lookup = %+v", got)
	}
	if out := loadWithKind(nil, nil, "./missing.js", ImportKindJSON); out.loaded != nil || out.err != nil {
		t.Fatalf("loadWithKind(nil) = %+v", out)
	}

	// Nor is a nil loader told of compilations.
	onCompiledWithKind(nil, ImportKindJS, "m.js", CompiledModule{}, false)
}

// TestPrecompileSourceLimit checks Precompile accepts a module exactly at the default source limit even though
// lowering makes it longer, and refuses one byte more before parsing it.
func TestPrecompileSourceLimit(t *testing.T) {
	// sized returns a module of exactly n bytes: one export of a string padded to fit.
	sized := func(n int) string {
		head, tail := "export const s = '", "';\n"
		return head + strings.Repeat("a", n-len(head)-len(tail)) + tail
	}

	// At the limit, the lowered module compiles under the limit plus the lowering overhead.
	if _, err := Precompile(sized(DefaultMaxSourceBytes), "at.js", false); err != nil {
		t.Fatalf("module at the limit: %v", err)
	}

	// Past the limit, the raw source is refused before lowering parses it.
	_, err := Precompile(sized(DefaultMaxSourceBytes+1), "over.js", false)
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("larger than %d bytes", DefaultMaxSourceBytes)) {
		t.Fatalf("module past the limit: %v", err)
	}
}
