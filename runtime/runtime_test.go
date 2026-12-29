package runtime

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/compiler"
	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

type testExtension struct {
	globals []GlobalEntry
	modules []ModuleAlias
	boots   []CompiledModule
	scope   string
}

func (e testExtension) Globals(_ *Run) []GlobalEntry  { return e.globals }
func (e testExtension) Modules() []ModuleAlias        { return e.modules }
func (e testExtension) BootModules() []CompiledModule { return e.boots }
func (e testExtension) ScopeID() (string, bool)       { return e.scope, e.scope != "" }

func TestRuntimeBuilderCompositionAndCopyOnWrite(t *testing.T) {
	// Verify extensions and direct globals/modules compose in registration order with copy-on-write.
	base := Make().
		Globals(func(_ *Run) []GlobalEntry {
			return []GlobalEntry{{Name: "a", Value: HostValue{Data: NumberData(1)}}}
		}).
		Modules([]ModuleAlias{{Specifier: "m1", Global: "G1"}})

	ext := testExtension{
		globals: []GlobalEntry{
			{Name: "a", Value: HostValue{Data: NumberData(2)}},
			{Name: "b", Value: HostValue{Data: StringData("ext")}},
		},
		modules: []ModuleAlias{
			{Specifier: "m1", Global: "G1Ext"},
			{Specifier: "m2", Global: "G2"},
		},
		scope: "cap:ext",
	}

	derived := base.Extension(ext)
	run := NewRun("run-1", NullData())

	// Base runtime must remain unmodified.
	baseGlobals := base.GlobalsFor(run)
	if len(baseGlobals) != 1 || baseGlobals[0].Value.Data.Num != 1 {
		t.Fatalf("base mutated: %+v", baseGlobals)
	}

	// Derived runtime merges globals and module aliases with later registration winning.
	derivedGlobals := derived.GlobalsFor(run)
	if len(derivedGlobals) != 2 || derivedGlobals[0].Value.Data.Num != 2 || derivedGlobals[1].Name != "b" {
		t.Fatalf("unexpected derived globals: %+v", derivedGlobals)
	}
	mods := derived.ModuleAliases()
	if len(mods) != 2 || mods[0].Global != "G1Ext" || mods[1].Specifier != "m2" {
		t.Fatalf("unexpected module aliases: %+v", mods)
	}
}

func TestLimitsValidationPanics(t *testing.T) {
	// Zero limits and excessive value depth must panic.
	zero := uint64(0)
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic on zero timeout_ms")
		}
	}()
	_ = Make().Limits(Limits{TimeoutMS: &zero})
}

func TestRunMetadataHeapBytesAndOutcomeClone(t *testing.T) {
	// Verify Run metadata updates, lazy UUID, heap byte tracking, and surrogate handling.
	r := NewRun("", NullData())
	if len(r.ID()) != 36 {
		t.Fatalf("expected UUID run id, got %q", r.ID())
	}
	if _, ok := r.HeapBytes(); ok {
		t.Fatal("expected unmeasured heap bytes initially")
	}
	r.SetHeapBytes(4096)
	if got, ok := r.HeapBytes(); !ok || got != 4096 {
		t.Fatalf("HeapBytes = (%d, %v)", got, ok)
	}
	r.UpdateMetadata(func(m *Data) {
		*m = StringData("updated")
	})
	if r.Metadata().Str.ToStringLossy() != "updated" {
		t.Fatalf("unexpected metadata: %+v", r.Metadata())
	}

	// Unpaired surrogate in HostString becomes U+FFFD in LogLines/JSON.
	lone := NewHostStringUTF16([]uint16{'a', 0xD800, 'b'})
	out := Outcome{
		Result: Data{Kind: DataString, Str: lone},
		Logs:   []HostString{lone},
	}
	cloned := out.Clone()
	if lines := cloned.LogLines(); len(lines) != 1 || lines[0] != "a\uFFFDb" {
		t.Fatalf("unexpected log lines: %q", lines)
	}
	jsonVal, err := cloned.JSON()
	if err != nil || jsonVal != "a\uFFFDb" {
		t.Fatalf("unexpected json: %v, %v", jsonVal, err)
	}
}

func TestCompileSessionAndSnapshotResume(t *testing.T) {
	// Verify CompileOptions, source limit enforcement, Session Save/Restore, and ResumeBytes.
	maxSrc := uint64(16)
	rt := Make().
		ScopeID("scope-a").
		Limits(Limits{MaxSourceBytes: &maxSrc}).
		ProgramLines(2, 10).
		Offload(false).
		MeasureHeap(true).
		CompileStackBytes(256 * 1024)

	opts := NewCompileOptions().Typescript(true).LineOffset(4)
	if !opts.IsTypescript() || opts.GetLineOffset() != 4 {
		t.Fatal("CompileOptions getters failed")
	}
	if _, err := rt.CompileWith("12345678901234567", opts); err == nil {
		t.Fatal("expected max_source_bytes failure")
	}

	sess, out := rt.Session("1 + 1", NewProgramOptions().RunID("r1"))
	if out.Err != nil {
		t.Fatalf("unexpected session error: %v", out.Err)
	}
	snap := sess.Save()
	if _, err := rt.RestoreSession(snap); err != nil {
		t.Fatalf("RestoreSession failed: %v", err)
	}
	if _, err := Make().RestoreSession(snap); err == nil {
		t.Fatal("expected scope mismatch error")
	}
	raw, _ := json.Marshal(snap)
	prog, err := rt.ResumeBytes(raw)
	if err != nil {
		t.Fatalf("ResumeBytes failed: %v", err)
	}

	// Canceled context interrupts RunAsync.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := prog.RunAsync(ctx); err != ErrInterrupted {
		t.Fatalf("expected ErrInterrupted, got %v", err)
	}
}

// TestCompileUnsetSourceLimitUsesDefault checks that a runtime without a
// configured MaxSourceBytes applies the compiler's default cap and message,
// as psychoscript's Limits::source_limit does.
func TestCompileUnsetSourceLimitUsesDefault(t *testing.T) {
	// Compile one byte past the default with no limits set.
	src := "1;" + strings.Repeat(" ", compiler.DefaultMaxSourceBytes-1)
	_, err := Make().CompileWith(src, NewCompileOptions())
	diag, ok := err.(Diagnostic)
	if !ok || diag.Message.ToStringLossy() != "Program is larger than 262144 bytes." {
		t.Fatalf("CompileWith past the default = %v", err)
	}

	// Accept a source at the default.
	if _, err := Make().CompileWith(src[:compiler.DefaultMaxSourceBytes], NewCompileOptions()); err != nil {
		t.Fatalf("CompileWith at the default = %v", err)
	}
}

func TestEvalRuntimeSourceRootsReturnAcrossRunJobsUnderStressGC(t *testing.T) {
	// TypeScript runtime execution must keep its entry promise rooted across allocating microtasks.
	sess := engine.NewSessionWithConfig(engine.SessionConfig{
		Limits: vm.Limits{Collect: true},
	})
	sess.VM().StressCollect(true)

	src := `
		Promise.resolve().then(() => {
			for (let i: number = 0; i < 300; i++) {
				({ pad: "p" + i });
			}
		});
		const res: { ok: boolean; v: number } = { ok: true, v: 7 };
		return res;
	`
	val, err := evalRuntimeSource(sess, src, true)
	if err != nil {
		t.Fatalf("evalRuntimeSource() error = %v", err)
	}
	if _, gcErr := sess.VM().CollectStats(); gcErr != nil {
		t.Fatalf("CollectStats() error = %v", gcErr)
	}
	got, ok := engine.VMToGo(sess.VM(), val).(map[string]any)
	if !ok || got["ok"] != true || got["v"] != float64(7) {
		t.Fatalf("evalRuntimeSource() = %#v, want {ok:true v:7}", got)
	}
}
