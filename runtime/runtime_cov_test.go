package runtime

import (
	"context"
	"math"
	"strings"
	"testing"
)

type stubLocale struct{ tag string }

func (s stubLocale) Locale() string { return s.tag }

type stubClock struct{ now int64 }

func (s stubClock) NowUnixMillis() int64            { return s.now }
func (s stubClock) TimeZoneOffsetMinutes(int64) int { return 0 }

type stubRandom struct{}

func (stubRandom) Float64() float64     { return 0.5 }
func (stubRandom) FillBytes(dst []byte) { clear(dst) }

func TestRuntimeBuildersCompileExecuteAndLiveSession(t *testing.T) {
	// Exercise Runtime builder methods, compilation, execution, LiveSession, and snapshot errors.
	rt := New().
		BootModules([]CompiledModule{{Name: "boot.js", Source: "export const x = 1;"}}).
		Translate(Translate{Functions: TranslateFunctionsDrop, Promises: TranslatePromisesAwait}).
		Locale(stubLocale{tag: "en-US"}).
		Clock(stubClock{now: 12345}).
		Random(stubRandom{}).
		ScopeID("scope-1")

	if _, err := rt.Compile("const a = 1;"); err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	if _, err := rt.CompileModule("export const a = 1;", "mod.js"); err != nil {
		t.Fatalf("CompileModule failed: %v", err)
	}
	if _, err := rt.CompileModuleWith("export const a: number = 1;", "mod.ts", NewCompileOptions().Typescript(true)); err != nil {
		t.Fatalf("CompileModuleWith failed: %v", err)
	}

	opts := NewProgramOptions().
		Typescript(true).
		Bindings([]Binding{{Name: NewHostString("x"), Value: NumberData(42)}}).
		RunID("run-exec")

	out := rt.Execute("1 + 2")
	if out.Err != nil {
		t.Fatalf("Execute failed: %v", out.Err)
	}
	outAsync, err := rt.ExecuteAsync(context.Background(), "1 + 2", opts)
	if err != nil || outAsync.Err != nil {
		t.Fatalf("ExecuteAsync failed: %v %v", err, outAsync.Err)
	}

	ls, err := rt.LiveSession("export function f() {}", opts)
	if err != nil || ls == nil {
		t.Fatalf("LiveSession failed: %v", err)
	}

	if _, err := rt.Resume(Snapshot{Version: 999}); err == nil {
		t.Fatal("expected unsupported snapshot version error")
	}
	if _, err := rt.ResumeBytes([]byte("{bad")); err == nil {
		t.Fatal("expected invalid JSON snapshot error")
	}
	if err := (SnapshotError{Reason: "bad snap"}).Error(); err != "bad snap" {
		t.Fatalf("unexpected SnapshotError: %q", err)
	}
}

func TestRunHeapStatsMetadataAndDataTypes(t *testing.T) {
	// Exercise Run metadata/heap stats, Data Copy/ToJSON, Diagnostic formatting, and Limits.Validate.
	r := NewRun("r-1", BoolData(true))
	r.SetMetadata(NumberData(7))
	if r.Metadata().Num != 7 {
		t.Fatalf("SetMetadata mismatch: %+v", r.Metadata())
	}
	r.SetHeapBytes(2048)
	stats := r.HeapStats()
	if stats.ReachableBytes != 2048 || stats.Measurements == 0 {
		t.Fatalf("unexpected HeapStats: %+v", stats)
	}

	complexData := Data{
		Kind: DataObject,
		Object: []DataEntry{
			{Key: NewHostString("null"), Value: NullData()},
			{Key: NewHostString("bool"), Value: BoolData(true)},
			{Key: NewHostString("num"), Value: NumberData(3.25)},
			{Key: NewHostString("str"), Value: StringData("hi")},
			{Key: NewHostString("arr"), Value: Data{Kind: DataArray, Array: []Data{NumberData(1), BoolData(false)}}},
		},
	}
	copied := complexData.Copy()
	if copied.Kind != DataObject || len(copied.Object) != 5 {
		t.Fatalf("unexpected copied Data: %+v", copied)
	}
	j := copied.ToJSON()
	m, ok := j.(map[string]any)
	if !ok || m["bool"] != true || m["str"] != "hi" {
		t.Fatalf("unexpected ToJSON: %#v", j)
	}

	diag := Diagnostic{Kind: DiagnosticRuntime, Message: NewHostString("boom")}
	if diag.MessageLossy() != "boom" || !strings.Contains(diag.Error(), "boom") {
		t.Fatalf("unexpected diagnostic: %q / %q", diag.MessageLossy(), diag.Error())
	}
	errOut := Outcome{Err: &diag}
	if _, err := errOut.JSON(); err == nil {
		t.Fatal("expected Outcome.JSON error when Outcome.Err is set")
	}
	if errOut.Clone().Err == nil {
		t.Fatal("expected Outcome.Clone to preserve Err")
	}

	zero := uint64(0)
	zero32 := uint32(0)
	over32 := uint32(MaxValueDepthLimit + 1)
	for _, lim := range []Limits{
		{TimeoutMS: &zero},
		{MaxHeapBytes: &zero},
		{MaxSourceBytes: &zero},
		{MaxSteps: &zero},
		{MaxValueDepth: &zero32},
		{MaxValueDepth: &over32},
	} {
		if err := lim.Validate(); err == nil {
			t.Errorf("expected Validate error for %+v", lim)
		}
	}
}

type singleExt struct{}

func (singleExt) Globals(*Run) []GlobalEntry {
	return []GlobalEntry{{Name: "extOnly", Value: HostValue{Data: NumberData(7)}}}
}
func (singleExt) Modules() []ModuleAlias {
	return []ModuleAlias{{Specifier: "ext:mod", Global: "target"}}
}
func (singleExt) BootModules() []CompiledModule {
	return []CompiledModule{{Name: "boot.js", Source: "export const ok = 1;"}}
}
func (singleExt) ScopeID() (string, bool)       { return "", false }

func TestRuntimeEdgeCasesAndValidation(t *testing.T) {
	// Zero-value Runtime should lazily initialize defaults via ensured().
	var zeroRT Runtime
	if got := zeroRT.ModuleAliases(); len(got) != 0 {
		t.Fatalf("expected empty module aliases on zero Runtime, got %v", got)
	}

	// SetHeapBytes clamps sentinel values to unmeasuredHeapBytes - 1.
	run := NewRun("clamp-run", NullData())
	run.SetHeapBytes(math.MaxUint64)
	if got, ok := run.HeapBytes(); !ok || got != math.MaxUint64-1 {
		t.Fatalf("expected clamped heap bytes, got %d (%v)", got, ok)
	}

	// Extension-only globals source fast path and nil Extension no-op.
	extRT := Make().Extension(nil).Extension(singleExt{})
	if g := extRT.GlobalsFor(run); len(g) != 1 || g[0].Name != "extOnly" {
		t.Fatalf("unexpected extension-only globals: %+v", g)
	}

	// Re-registering direct Globals and Modules replaces the prior direct source.
	replacedRT := Make().
		Globals(func(*Run) []GlobalEntry { return []GlobalEntry{{Name: "first"}} }).
		Globals(func(*Run) []GlobalEntry { return []GlobalEntry{{Name: "second"}} }).
		Modules([]ModuleAlias{{Specifier: "a", Global: "1"}}).
		Modules([]ModuleAlias{{Specifier: "b", Global: "2"}})
	if g := replacedRT.GlobalsFor(run); len(g) != 1 || g[0].Name != "second" {
		t.Fatalf("expected replaced direct globals, got %+v", g)
	}
	if m := replacedRT.ModuleAliases(); len(m) != 1 || m[0].Specifier != "b" {
		t.Fatalf("expected replaced direct modules, got %+v", m)
	}

	// Empty program / module compilation and LiveSession error propagation.
	if _, err := Make().CompileWith("   \n\t ", NewCompileOptions().LineOffset(4)); err == nil {
		t.Fatal("expected syntax diagnostic for empty program")
	}
	maxSrc := uint64(3)
	if _, err := Make().Limits(Limits{MaxSourceBytes: &maxSrc}).CompileModuleWith("export const x = 1;", "big.js", NewCompileOptions()); err == nil {
		t.Fatal("expected max_source_bytes diagnostic for oversized module")
	}
	if out := Make().Program("   ", NewProgramOptions()).Run(); out.Err == nil {
		t.Fatal("expected Program.Run diagnostic for empty source")
	}
	if _, err := Make().LiveSession("   ", NewProgramOptions()); err == nil {
		t.Fatal("expected LiveSession diagnostic for empty source")
	}

	// HostString surrogate pair decoding and Data.ToJSON edge kinds.
	emoji := NewHostStringUTF16([]uint16{0xD83D, 0xDE00})
	if got := emoji.ToStringLossy(); got != "😀" {
		t.Fatalf("expected decoded surrogate pair emoji, got %q", got)
	}
	if got := (Data{Kind: DataFunctionMarker}).ToJSON(); got != "[Function]" {
		t.Fatalf("expected [Function], got %#v", got)
	}
	if got := (Data{Kind: DataKind(255)}).ToJSON(); got != nil {
		t.Fatalf("expected nil for unknown DataKind, got %#v", got)
	}
}
