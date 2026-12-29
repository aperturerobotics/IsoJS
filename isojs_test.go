package isojs_test

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	ps "github.com/aperturerobotics/isojs"
	"github.com/aperturerobotics/isojs/bytecode"
	"github.com/aperturerobotics/isojs/compiler"
	"github.com/aperturerobotics/isojs/exec"
	"github.com/aperturerobotics/isojs/foundation"
	"github.com/aperturerobotics/isojs/hostfunc"
	"github.com/aperturerobotics/isojs/run"
	psruntime "github.com/aperturerobotics/isojs/runtime"
	"github.com/aperturerobotics/isojs/sessions"
	"github.com/aperturerobotics/isojs/snapshot"
)

// expectedGlobals is the exact built-in global binding order.
var expectedGlobals = []string{
	"require", "undefined", "NaN", "Infinity", "Object", "Function", "Array",
	"Math", "JSON", "console", "Promise", "Symbol", "Iterator", "Number",
	"BigInt", "String", "Boolean", "parseInt", "parseFloat", "isFinite",
	"isNaN", "Date", "RegExp", "Map", "Set", "WeakMap", "WeakSet", "WeakRef",
	"FinalizationRegistry", "URL",
	"URLSearchParams", "Headers", "ArrayBuffer", "DataView", "Uint8Array",
	"Buffer", "Uint16Array", "Uint32Array", "Int32Array", "Float32Array",
	"Float64Array", "Int8Array", "Uint8ClampedArray", "Int16Array",
	"Float16Array", "BigInt64Array", "BigUint64Array", "TextEncoder",
	"TextDecoder", "encodeURI", "encodeURIComponent", "decodeURI",
	"decodeURIComponent", "atob", "btoa", "crypto", "structuredClone",
	"Error", "TypeError", "RangeError", "SyntaxError", "ReferenceError",
	"EvalError", "URIError", "AggregateError",
}

func TestGlobalNames(t *testing.T) {
	// Verify length, order, key entries, and uniqueness.
	names := ps.GlobalNames()
	if len(names) != 65 {
		t.Fatalf("len(GlobalNames()) = %d, want 65", len(names))
	}
	if names[0] != "require" || names[len(names)-1] != "AggregateError" {
		t.Fatalf("first/last = %q/%q, want require/AggregateError", names[0], names[len(names)-1])
	}
	for _, key := range []string{"Object", "Promise", "JSON", "Buffer", "structuredClone", "Float16Array", "crypto"} {
		if !slices.Contains(names, key) {
			t.Errorf("GlobalNames() missing %q", key)
		}
	}
	if !slices.Equal(names, expectedGlobals) {
		t.Fatalf("GlobalNames() = %v, want %v", names, expectedGlobals)
	}
	seen := make(map[string]bool, len(names))
	for i, n := range names {
		if n == "" {
			t.Errorf("GlobalNames()[%d] is empty", i)
		}
		if seen[n] {
			t.Errorf("GlobalNames() duplicate %q", n)
		}
		seen[n] = true
	}

	// Mutating one result must not affect later calls.
	names[0] = "mutated"
	slices.Reverse(names)
	again := ps.GlobalNames()
	if !slices.Equal(again, expectedGlobals) {
		t.Fatalf("GlobalNames() changed after caller mutation: %v", again)
	}
	if &again[0] == &ps.GlobalNames()[0] {
		t.Fatal("GlobalNames() returned shared backing storage")
	}
}

func TestConstants(t *testing.T) {
	// Verify facade-level constants.
	if ps.DefaultMaxSourceBytes != 256*1024 {
		t.Errorf("DefaultMaxSourceBytes = %d", ps.DefaultMaxSourceBytes)
	}
	if ps.MaxValueDepthLimit != 256 {
		t.Errorf("MaxValueDepthLimit = %d", ps.MaxValueDepthLimit)
	}
	var done, susp ps.RunOutcomeKind = ps.RunOutcomeDone, ps.RunOutcomeSuspended
	if done == susp {
		t.Error("RunOutcomeDone == RunOutcomeSuspended")
	}
	if !ps.DoneOutcome(ps.Outcome{}).IsDone() || ps.DoneOutcome(ps.Outcome{}).Kind != ps.RunOutcomeDone {
		t.Error("DoneOutcome kind mismatch")
	}
	if !ps.SuspendedOutcome(ps.Suspended{}).IsSuspended() || ps.SuspendedOutcome(ps.Suspended{}).Kind != ps.RunOutcomeSuspended {
		t.Error("SuspendedOutcome kind mismatch")
	}
}

// echoRuntime returns a Runtime whose programs finish with "ok:<source>" and
// record the entry prototype they were started with.
func echoRuntime(entry *int) *ps.Runtime {
	rt := ps.NewRuntime(ps.RuntimeSetup{CompileStackBytes: 4096})
	rt.StartFn = func(_ *ps.Runtime, code ps.Code, entryProto int, _ *ps.ProgramOptions) (*ps.Running, *ps.Outcome) {
		vm := &ps.VM{CallMainFn: func(v *ps.VM, e int) {
			if entry != nil {
				*entry = e
			}
			v.Outcome = &ps.Outcome{Value: "ok:" + code.Source}
		}}
		return ps.NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
	}
	return rt
}

func TestProgramRunVariants(t *testing.T) {
	// Run, RunAsync, RunResumable, and RunResumableAsync all complete.
	var entry int
	rt := echoRuntime(&entry)

	p := ps.NewProgramWithEntry(rt, ps.Code{Source: "a()", TypeScript: true}, 7, nil)
	if got := p.CompileStackBytes(); got != 4096 {
		t.Fatalf("CompileStackBytes() = %d", got)
	}
	out, err := p.Run()
	if err != nil || out.Value != "ok:a()" || entry != 7 {
		t.Fatalf("Run() = %+v, %v entry=%d", out, err, entry)
	}
	p.Close()

	out, err = ps.NewProgram(rt, ps.Code{Source: "b()"}, &ps.ProgramOptions{TimeoutMS: 1000}).RunAsync(t.Context())
	if err != nil || out.Value != "ok:b()" {
		t.Fatalf("RunAsync() = %+v, %v", out, err)
	}

	res, err := ps.NewProgram(rt, ps.Code{Source: "c()"}, nil).RunResumable()
	if err != nil || !res.IsDone() || res.Outcome.Value != "ok:c()" {
		t.Fatalf("RunResumable() = %+v, %v", res, err)
	}

	res, err = ps.NewProgram(rt, ps.Code{Source: "d()"}, nil).RunResumableAsync(t.Context())
	if err != nil || res.Kind != ps.RunOutcomeDone || res.Outcome.Value != "ok:d()" {
		t.Fatalf("RunResumableAsync() = %+v, %v", res, err)
	}

	// A Running built with New uses the default entry and keeps its fields.
	r := ps.New(&ps.VM{}, "src", true)
	if r.Code != "src" || !r.TypeScript || r.VM == nil {
		t.Fatalf("New() = %+v", r)
	}
	if r2 := ps.NewWithEntry(&ps.VM{}, "x", 3, false); r2.EntryProto != 3 {
		t.Fatalf("NewWithEntry().EntryProto = %d", r2.EntryProto)
	}
}

func TestCompileFailureOutcome(t *testing.T) {
	// A start failure is surfaced as the run's Outcome diagnostic.
	rt := ps.NewRuntime(ps.RuntimeSetup{})
	rt.StartFn = func(*ps.Runtime, ps.Code, int, *ps.ProgramOptions) (*ps.Running, *ps.Outcome) {
		return nil, &ps.Outcome{Err: &ps.Diagnostic{Kind: ps.DiagnosticKind(3), Message: "syntax error"}}
	}
	out, err := ps.NewProgram(rt, ps.Code{Source: "("}, nil).Run()
	if err != nil || out.Err == nil || out.Err.Message != "syntax error" {
		t.Fatalf("Run() = %+v, %v", out, err)
	}
	if out.Err.Error() == "" {
		t.Fatal("Diagnostic.Error() is empty")
	}
}

func TestSuspenderAfterCompletion(t *testing.T) {
	// Suspending a finished run returns its done outcome.
	p := ps.NewProgram(echoRuntime(nil), ps.Code{Source: "fin()"}, nil)
	var susp ps.Suspender = p.Suspender()
	if _, err := p.RunResumable(); err != nil {
		t.Fatalf("RunResumable() error = %v", err)
	}
	res, err := susp.Suspend(nil)
	if err != nil || !res.IsDone() || res.Outcome.Value != "ok:fin()" {
		t.Fatalf("Suspend() after completion = %+v, %v", res, err)
	}
}

func TestSuspendAndResume(t *testing.T) {
	// Suspend an active run, then resume it from the snapshot.
	started := make(chan struct{})
	call := &ps.HostCall{ID: 1, Path: "fetch"}
	var resumed atomic.Int32

	rt := ps.NewRuntime(ps.RuntimeSetup{})
	rt.StartFn = func(_ *ps.Runtime, code ps.Code, entryProto int, _ *ps.ProgramOptions) (*ps.Running, *ps.Outcome) {
		// Configure a VM that signals startup and yields when suspension is requested.
		vm := &ps.VM{}
		vm.Host.Calls = []*ps.HostCall{call}
		vm.CallMainFn = func(*ps.VM, int) { close(started) }
		vm.ContinueFramesFn = func(v *ps.VM) {
			if v.Host.Shared != nil && v.Host.Shared.Requested() {
				v.Suspended = true
			}
		}
		return ps.NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
	}
	rt.StartForResumeFn = func(_ *ps.Runtime, h ps.SnapshotHeader) (*ps.Running, error) {
		vm := &ps.VM{ContinueFramesFn: func(v *ps.VM) {
			resumed.Add(1)
			v.Outcome = &ps.Outcome{Value: "resumed:" + h.Code}
		}}
		return ps.New(vm, h.Code, h.TypeScript), nil
	}

	p := ps.NewProgram(rt, ps.Code{Source: "work()"}, nil)
	susp := p.Suspender()
	type result struct {
		res ps.RunOutcome
		err error
	}
	runCh := make(chan result, 1)
	go func() {
		res, err := p.RunResumable()
		runCh <- result{res, err}
	}()

	<-started
	suspRes, err := susp.Suspend(nil)
	if err != nil || !suspRes.IsSuspended() {
		t.Fatalf("Suspend() = %+v, %v", suspRes, err)
	}
	run := <-runCh
	if run.err != nil || run.res.Kind != ps.RunOutcomeSuspended {
		t.Fatalf("RunResumable() = %+v, %v", run.res, run.err)
	}
	if !call.Detached.Load() {
		t.Fatal("host call not detached on suspend")
	}
	if suspRes.Suspended.State.Header.Code != "work()" {
		t.Fatalf("snapshot header = %+v", suspRes.Suspended.State.Header)
	}

	next, err := ps.Resume(rt, &suspRes.Suspended.State)
	if err != nil {
		t.Fatalf("Resume() error = %v", err)
	}
	out, err := next.Run()
	if err != nil || out.Value != "resumed:work()" || resumed.Load() != 1 {
		t.Fatalf("resumed Run() = %+v, %v steps=%d", out, err, resumed.Load())
	}
	next.Close()

	// A nil snapshot is rejected with a SnapshotError.
	var se *ps.SnapshotError
	if _, err := ps.Resume(rt, nil); !errors.As(err, &se) {
		t.Fatalf("Resume(nil) error = %v, want *SnapshotError", err)
	}
}

func TestSessions(t *testing.T) {
	// Durable and live sessions save, restore, and close through the facade.
	rt := ps.NewRuntime(ps.RuntimeSetup{})
	rt.StartFn = func(_ *ps.Runtime, code ps.Code, entryProto int, _ *ps.ProgramOptions) (*ps.Running, *ps.Outcome) {
		return ps.NewWithEntry(&ps.VM{}, code.Source, entryProto, code.TypeScript), nil
	}

	sess := ps.NewSession(rt, ps.Code{Source: "let x = 1;"}, nil)
	out := sess.DriveSession(func(v *ps.VM) { v.Outcome = &ps.Outcome{Value: "call"} })
	if out.Value != "call" {
		t.Fatalf("DriveSession() = %+v", out)
	}
	snap, err := sess.SaveSession()
	if err != nil || !snap.Header.IsSession {
		t.Fatalf("SaveSession() = %+v, %v", snap.Header, err)
	}

	// Restore the saved session and verify Resume rejects session snapshots.
	restored, err := ps.RestoreSession(rt, &snap)
	if err != nil || restored.SessionVM() == nil {
		t.Fatalf("RestoreSession() = %v, %v", restored, err)
	}
	if _, err := ps.Resume(rt, &snap); err == nil {
		t.Fatal("Resume() accepted a session snapshot")
	}
	restored.Close()
	sess.Close()

	live := ps.NewLiveSession(rt, ps.Code{Source: "live()"}, nil)
	if live.SessionVM() == nil || live.SessionVM().Live == nil {
		t.Fatal("NewLiveSession() did not initialize live roots")
	}
	live.Close()
}

func TestSharedAndSnapshotError(t *testing.T) {
	// Fresh shared state has no pending request; snapshot errors keep messages.
	s := ps.NewShared()
	var watch ps.SuspendWatch = s
	if watch.Requested() {
		t.Fatal("NewShared().Requested() = true")
	}
	err := ps.NewSnapshotError("bad snapshot")
	if err.Error() != "bad snapshot" || err.Message != "bad snapshot" {
		t.Fatalf("NewSnapshotError() = %v", err)
	}
	if _, ok := errors.AsType[*ps.SnapshotError](error(err)); !ok {
		t.Fatal("errors.As failed for *SnapshotError")
	}
	if ps.ErrInterrupted == nil || ps.ErrInterrupted.Error() == "" {
		t.Fatal("ErrInterrupted is empty")
	}
}

func TestProgramTypeAliases(t *testing.T) {
	// Exercise the plain data types re-exported from the program package.
	var q ps.TaskQueue
	q.Enqueue(ps.TaskResult{PromiseID: 9, Settlement: ps.Settlement{Kind: ps.SettlementKind(0), Value: 1}})
	if !q.HasReady() {
		t.Fatal("TaskQueue.HasReady() = false after Enqueue")
	}
	if got := q.PollReady(); len(got) != 1 || got[0].PromiseID != 9 {
		t.Fatalf("TaskQueue.PollReady() = %+v", got)
	}

	// Verify auxiliary value and error aliases instantiate cleanly.
	_ = ps.Limits{}
	_ = ps.Host{}
	_ = ps.CPUMeter{Carried: ps.Carried{SliceUsed: time.Millisecond}}
	_ = ps.Refusal{Kind: ps.RefusalKind(0)}
	_ = ps.RefusalCall{CallID: 1, Path: "p"}
	_ = ps.RunningCall{Key: "k", Path: "p"}
	se := &ps.SuspendError{Message: "busy"}
	if se.Error() == "" {
		t.Fatal("SuspendError.Error() is empty")
	}
}

func TestProviders(t *testing.T) {
	// System clock returns a plausible current time.
	var clock ps.ClockProvider = ps.SystemClock{}
	now, err := clock.NowMillis()
	if err != nil || now <= 0 {
		t.Fatalf("SystemClock.NowMillis() = %d, %v", now, err)
	}

	// Fixed clock is fully controlled.
	fixed := ps.NewFixedClock(1000)
	if ms, err := fixed.NowMillis(); err != nil || ms != 1000 {
		t.Fatalf("FixedClock.NowMillis() = %d, %v", ms, err)
	}
	fixed.Set(5)
	if got := fixed.Advance(10); got != 15 {
		t.Fatalf("FixedClock.Advance() = %d, want 15", got)
	}

	// Disabled clock reports ErrClockDisabled.
	clock = ps.DisabledClock{}
	if _, err := clock.NowMillis(); !errors.Is(err, ps.ErrClockDisabled) {
		t.Fatalf("DisabledClock error = %v", err)
	}

	// Seeded random is deterministic and in [0, 1).
	a, b := ps.NewSeededRandom(42), ps.NewSeededRandom(42)
	var rnd ps.RandomProvider = a
	for range 8 {
		x, err := rnd.NextFloat64()
		y, _ := b.NextFloat64()
		if err != nil || x != y || x < 0 || x >= 1 {
			t.Fatalf("SeededRandom mismatch: %v %v %v", x, y, err)
		}
	}

	// Disabled random reports ErrRandomDisabled.
	rnd = ps.DisabledRandom{}
	if _, err := rnd.NextFloat64(); !errors.Is(err, ps.ErrRandomDisabled) {
		t.Fatalf("DisabledRandom error = %v", err)
	}
}

func TestLocale(t *testing.T) {
	// Parse and canonicalize valid tags.
	tag, err := ps.ParseLocale("zh-hans-cn")
	if err != nil || tag.Language != "zh" || tag.Script != "Hans" || tag.Region != "CN" {
		t.Fatalf("ParseLocale() = %+v, %v", tag, err)
	}
	if tag.String() != "zh-Hans-CN" {
		t.Fatalf("LocaleTag.String() = %q", tag.String())
	}
	if c, err := ps.CanonicalizeLocale("EN-us"); err != nil || c != "en-US" {
		t.Fatalf("CanonicalizeLocale() = %q, %v", c, err)
	}

	// Invalid tags report ErrInvalidLocaleTag.
	for _, bad := range []string{"", "1x", "en-!!"} {
		if _, err := ps.ParseLocale(bad); !errors.Is(err, ps.ErrInvalidLocaleTag) {
			t.Errorf("ParseLocale(%q) error = %v", bad, err)
		}
		if _, err := ps.CanonicalizeLocale(bad); !errors.Is(err, ps.ErrInvalidLocaleTag) {
			t.Errorf("CanonicalizeLocale(%q) error = %v", bad, err)
		}
	}

	// Comparison is case-folded with exact-order tie breaks.
	var en ps.LocaleTag
	if ps.CompareLocaleStrings("apple", "Banana", en) >= 0 {
		t.Error("apple should sort before Banana")
	}
	if ps.CompareLocaleStrings("same", "same", en) != 0 {
		t.Error("equal strings should compare 0")
	}
	if ps.CompareLocaleStrings("A", "a", en) >= 0 {
		t.Error("A should sort before a on tie")
	}
}

func TestTest262(t *testing.T) {
	// Valid frontmatter with flags and a negative block.
	src := "/*---\n" +
		"description: \"negative module\"\n" +
		"esid: sec-x\n" +
		"includes: [assert.js]\n" +
		"flags: [module, onlyStrict]\n" +
		"negative:\n" +
		"  phase: parse\n" +
		"  type: SyntaxError\n" +
		"---*/\n" +
		"export {};\n"
	meta, err := ps.ParseTest262Frontmatter(src)
	if err != nil {
		t.Fatalf("ParseTest262Frontmatter() error = %v", err)
	}
	if meta.Description != "negative module" || meta.Esid != "sec-x" {
		t.Errorf("metadata = %+v", meta)
	}
	if !slices.Equal(meta.Includes, []string{"assert.js"}) || !slices.Equal(meta.Flags, []string{"module", "onlyStrict"}) {
		t.Errorf("includes/flags = %v/%v", meta.Includes, meta.Flags)
	}
	if !meta.IsModule() || !meta.RequiresStrict() || meta.IsAsync() {
		t.Errorf("flag helpers mismatch for %v", meta.Flags)
	}
	want := ps.Test262Negative{Phase: "parse", Type: "SyntaxError"}
	if meta.Negative == nil || *meta.Negative != want {
		t.Errorf("Negative = %+v, want %+v", meta.Negative, want)
	}

	// Missing frontmatter reports ErrMissingFrontmatter.
	var empty ps.Test262Metadata
	for _, bad := range []string{"const x = 1;", "/*--- unclosed"} {
		got, err := ps.ParseTest262Frontmatter(bad)
		if !errors.Is(err, ps.ErrMissingFrontmatter) {
			t.Errorf("ParseTest262Frontmatter(%q) error = %v", bad, err)
		}
		if got.Description != empty.Description || got.Negative != nil {
			t.Errorf("ParseTest262Frontmatter(%q) = %+v, want zero", bad, got)
		}
	}
}

func TestThreadClock(t *testing.T) {
	// Pin the goroutine so the clock tracks a single OS thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	start, ok := ps.CurrentThreadClockNow()
	if start < 0 {
		t.Fatalf("CurrentThreadClockNow() = %v, %v", start, ok)
	}
	var clock ps.ThreadClock = ps.CurrentThreadClock()
	clone := clock.Clone()
	defer clone.Close()

	// Burn some CPU so a measuring platform observes progress.
	deadline := time.Now().Add(20 * time.Millisecond)
	var sink uint64
	for time.Now().Before(deadline) {
		sink++
	}
	_ = sink

	a := clock.Now()
	b := clone.Now()
	end, _ := ps.CurrentThreadClockNow()
	if a < 0 || b < 0 || end < start {
		t.Fatalf("thread clock went backwards: start=%v end=%v a=%v b=%v", start, end, a, b)
	}
	if ok && end == start {
		t.Fatalf("CurrentThreadClockNow() did not advance: %v", end)
	}
	clock.Close()
	clock.Close()
}

// readyFuture completes immediately with a fixed value.
type readyFuture struct{ v int }

func (f readyFuture) Poll(cx *ps.ExecContext) ps.Poll[int] {
	if cx == nil {
		return ps.Poll[int]{}
	}
	return ps.Poll[int]{Value: f.v, Ready: true}
}

func TestExecAliases(t *testing.T) {
	// Facade Future/Poll/ExecContext types interoperate with exec helpers.
	var woke atomic.Int32
	var w ps.Waker = ps.WakerFunc(func() { woke.Add(1) })
	cx := exec.NewContext(w)
	var ctx *ps.ExecContext = cx
	ctx.Waker().Wake()
	if woke.Load() != 1 {
		t.Fatalf("Waker not called: %d", woke.Load())
	}

	var fut ps.Future[int] = readyFuture{v: 5}
	var boxed ps.BoxFuture[int] = fut
	if p := boxed.Poll(ctx); !p.Ready || p.Value != 5 {
		t.Fatalf("Poll() = %+v", p)
	}
	if v, ok := exec.BlockOn[int](boxed); !ok || v != 5 {
		t.Fatalf("BlockOn() = %v, %v", v, ok)
	}
	var pending ps.Poll[string] = exec.Pending[string]()
	if pending.Ready {
		t.Fatal("Pending() reported ready")
	}
}

func TestSessionsAliases(t *testing.T) {
	// Session value helpers work through the facade aliases.
	var v ps.Val = sessions.Num(2.5)
	if f, ok := v.AsFloat64(); !ok || f != 2.5 {
		t.Fatalf("Val.AsFloat64() = %v, %v", f, ok)
	}
	if !ps.Val(sessions.Undefined()).IsUndefined() {
		t.Fatal("Undefined() not undefined")
	}
	if b, ok := ps.Val(sessions.Bool(true)).AsBool(); !ok || !b {
		t.Fatalf("Val.AsBool() = %v, %v", b, ok)
	}
	var args ps.Args
	if args.Len() != 0 || !args.IsEmpty() || !args.Get(0).IsUndefined() {
		t.Fatal("zero Args not empty")
	}
	var (
		_ *ps.Session
		_ *ps.LiveSession
		_ ps.Root
		_ *ps.HostCtx
	)
}

func TestCollectorAndJSONAliases(t *testing.T) {
	// HeapStats records publication and pauses.
	var stats ps.HeapStats
	stats.PublishStats(3, 2, 1, 4)
	stats.RecordPause(100)
	if stats.Objects != 3 || stats.PeakObjects < 3 || stats.Steps != 1 || stats.GCNs != 100 {
		t.Fatalf("HeapStats = %+v", stats)
	}

	// Json holds any decoded JSON shape.
	var doc ps.Json = map[string]any{"a": []any{1.0, "x", nil, true}}
	m, ok := doc.(map[string]any)
	if !ok || len(m["a"].([]any)) != 4 {
		t.Fatalf("Json value = %#v", doc)
	}
}

func TestFoundationAliases(t *testing.T) {
	// Data aliases foundation.Data and keeps its behavior.
	var d ps.Data = foundation.ObjectData([]foundation.Field{
		{Key: foundation.NewHostString("a"), Value: foundation.IntData(1)},
		{Key: foundation.NewHostString("b"), Value: foundation.TextData("x")},
	})
	if got := d.ToJSONString(); got != `{"a":1,"b":"x"}` {
		t.Errorf("Data.ToJSONString() = %q", got)
	}
	if v, ok := d.Get("a"); !ok || v.Kind != foundation.DataNumber {
		t.Errorf("Data.Get(a) = %+v, %v", v, ok)
	}
	if !ps.Data(foundation.NullData()).IsNull() || !d.Equal(d.Copy()) {
		t.Error("Data null/copy behavior mismatch")
	}

	// Clock aliases foundation.Clock and its constants interoperate.
	var c ps.Clock = foundation.ClockThreadCPU
	if c == foundation.ClockWall {
		t.Error("ClockThreadCPU == ClockWall")
	}
	lim := foundation.Limits{Clock: c}
	if lim.Clock != foundation.ClockThreadCPU {
		t.Errorf("Limits.Clock = %v", lim.Clock)
	}

	// Interrupted is an error with a stable message.
	var err error = ps.Interrupted{}
	if err.Error() != "The run was interrupted." {
		t.Errorf("Interrupted.Error() = %q", err.Error())
	}
	if _, ok := errors.AsType[ps.Interrupted](err); !ok {
		t.Error("errors.As(Interrupted) failed")
	}
}

// testExtension overrides one Extension hook on top of snapshot defaults.
type testExtension struct{ snapshot.BaseExtension }

func (testExtension) Modules() [][2]string { return [][2]string{{"std:test", "test"}} }

func TestSnapshotAliases(t *testing.T) {
	// Extension accepts snapshot implementations.
	var ext ps.Extension = testExtension{}
	if mods := ext.Modules(); len(mods) != 1 || mods[0] != [2]string{"std:test", "test"} {
		t.Errorf("Extension.Modules() = %v", mods)
	}
	if ext.Globals(nil) != nil || ext.BootModules() != nil {
		t.Error("Extension default hooks returned values")
	}
	if id, ok := ext.ScopeID(); ok || id != "" {
		t.Errorf("Extension.ScopeID() = %q, %v", id, ok)
	}

	// AllocatedBytes sums and accumulates categories.
	a := ps.AllocatedBytes{HeapChunks: 1, HeapPayload: 2, ProtosOwned: 3, ProtosShared: 4, Atoms: 5, VMTables: 6, Host: 7}
	if a.Total() != 28 {
		t.Errorf("AllocatedBytes.Total() = %d, want 28", a.Total())
	}
	a.AddAssign(snapshot.AllocatedBytes{Host: 2})
	if a.Host != 9 || a.Total() != 30 {
		t.Errorf("AllocatedBytes after AddAssign = %+v", a)
	}
}

func TestDecodeErrorAlias(t *testing.T) {
	// Decoding garbage yields a *DecodeError through the facade alias.
	_, derr := bytecode.CompiledModuleFromBytes([]byte("bad"))
	if derr == nil {
		t.Fatal("CompiledModuleFromBytes(bad) succeeded")
	}
	var de *ps.DecodeError = derr
	if de.Message() == "" || de.Error() != de.Message() {
		t.Errorf("DecodeError message = %q, error = %q", de.Message(), de.Error())
	}
	var err error = derr
	var target *ps.DecodeError
	if !errors.As(err, &target) || target != derr {
		t.Error("errors.As(*DecodeError) failed")
	}
}

func TestCompiledAliases(t *testing.T) {
	// Compiled exposes the compiled program metadata.
	c, diag := run.CompileProgram("1 + 1", false, 2, ps.DefaultMaxSourceBytes, run.RunStackBudget)
	if diag != nil {
		t.Fatalf("CompileProgram diagnostic: %+v", diag)
	}
	var compiled *ps.Compiled = c
	if compiled.Code() != "1 + 1" || compiled.IsTypeScript() || compiled.LineOffset() != 2 {
		t.Errorf("Compiled = %q ts=%v off=%d", compiled.Code(), compiled.IsTypeScript(), compiled.LineOffset())
	}
	if compiled.String() != "Compiled{bytes: 5}" {
		t.Errorf("Compiled.String() = %q", compiled.String())
	}

	// CompiledModule exposes module metadata and round-trips through bytes.
	m, diag := run.CompileModule("export const x = 1;", "mod", true, 0, ps.DefaultMaxSourceBytes)
	if diag != nil {
		t.Fatalf("CompileModule diagnostic: %+v", diag)
	}
	var mod *ps.CompiledModule = m
	if mod.Name() != "mod" || mod.Code() != "export const x = 1;" || !mod.IsTypeScript() || mod.LineOffset() != 0 {
		t.Errorf("CompiledModule metadata mismatch: %s", mod)
	}
	back, err := run.CompiledModuleFromBytes(mod.ToBytes())
	if err != nil {
		t.Fatalf("CompiledModuleFromBytes: %v", err)
	}
	var round *ps.CompiledModule = back
	if round.Name() != mod.Name() || round.Code() != mod.Code() {
		t.Errorf("round-trip mismatch: %s vs %s", round, mod)
	}
}

func TestHostValueAliases(t *testing.T) {
	// HostString handles well-formed and lone-surrogate strings.
	var s ps.HostString = hostfunc.NewHostString("hi")
	if str, ok := s.AsStr(); !ok || str != "hi" || !s.EqualStr("hi") {
		t.Errorf("HostString(hi) = %q, %v", str, ok)
	}
	var lone ps.HostString = hostfunc.HostStringFromUTF16([]uint16{0xD800})
	if lone.IsWellFormed() {
		t.Error("lone surrogate reported well-formed")
	}

	// HostValue constructors and accessors.
	var obj ps.HostValue = hostfunc.ObjectValue(hostfunc.HostProperty{Key: s, Value: hostfunc.NumberValue(3)})
	if v, ok := obj.Get("hi"); !ok {
		t.Error("HostValue.Get(hi) missing")
	} else if n, ok := v.AsFloat64(); !ok || n != 3 {
		t.Errorf("HostValue number = %v, %v", n, ok)
	}

	// HostError and Failure are errors.
	var he *ps.HostError = hostfunc.NamedHostError("TypeError", "bad")
	if he.Error() != "TypeError: bad" {
		t.Errorf("HostError.Error() = %q", he.Error())
	}
	var f *ps.Failure = hostfunc.NewFailure("ExecutionFailure", "missing").WithSuggestions("try")
	if f.Error() != "missing" || f.Kind != "ExecutionFailure" || len(f.Suggestions) != 1 {
		t.Errorf("Failure = %+v", f)
	}

	// HostResult and Returned wrap values and thrown errors.
	var ok ps.HostResult = hostfunc.OkResult(hostfunc.BoolValue(true))
	var bad ps.HostResult = hostfunc.ErrResult(hostfunc.ErrorValue(he))
	if ok.IsErr() || !bad.IsErr() {
		t.Error("HostResult.IsErr mismatch")
	}
	var ret ps.Returned = hostfunc.ReturnValue(hostfunc.NullValue())
	if ret.Kind != hostfunc.ReturnedNow || ret.Now.IsErr() {
		t.Errorf("Returned = %+v", ret)
	}

	// TypedArray and TypedKind describe binary data.
	var kind ps.TypedKind = hostfunc.TypedKindUint16
	if kind.Size() != 2 || kind.Name() != "Uint16Array" {
		t.Errorf("TypedKind = %d %q", kind.Size(), kind.Name())
	}
	ta, good := hostfunc.NewTypedArray(kind, []byte{1, 0, 2, 0})
	if !good {
		t.Fatal("NewTypedArray failed")
	}
	var arr *ps.TypedArray = ta
	if arr.Kind() != kind || arr.Len() != 2 || arr.ByteLen() != 4 || !slices.Equal(arr.Values(), []float64{1, 2}) {
		t.Errorf("TypedArray = %s values=%v", arr, arr.Values())
	}
}

func TestHostFunctionAliases(t *testing.T) {
	// Call carries a stable key and suspension flag.
	var suspending atomic.Bool
	suspending.Store(true)
	var call *ps.Call = hostfunc.NewCall("run", 7, &suspending)
	if call.Key() != "run:7" || !call.Suspending() {
		t.Errorf("Call = %s suspending=%v", call, call.Suspending())
	}

	// SuspendGuard toggles between active and released.
	var guard *ps.SuspendGuard = hostfunc.NewSuspendGuard("socket open")
	if !guard.IsActive() || guard.Reason() != "socket open" {
		t.Error("SuspendGuard initial state mismatch")
	}

	// HostFunction builders configure call type, guards, and snapshot hooks.
	hooks := &ps.SnapshotHooks{
		Encode: func(v *hostfunc.HostValue) (hostfunc.HostValue, *hostfunc.HostError) { return *v, nil },
		Decode: func(v hostfunc.HostValue) hostfunc.HostValue { return v },
	}
	var fn *ps.HostFunction = hostfunc.NewHostFunction(func(args []hostfunc.HostValue, _ *hostfunc.Call) hostfunc.Returned {
		return hostfunc.ReturnValue(hostfunc.NumberValue(float64(len(args))))
	}).Named("count").Thenable().BlocksSuspend(guard).Snapshot(hooks.Encode, hooks.Decode)
	var ct ps.CallType = fn.CallType()
	if ct != hostfunc.CallTypeSyncThenable || fn.Name() != "count" || fn.SuspendGuard() != guard || fn.SnapshotHooks() == nil {
		t.Errorf("HostFunction config mismatch: %s type=%d", fn, ct)
	}
	if got := fn.CallSync([]hostfunc.HostValue{hostfunc.NullValue(), hostfunc.NullValue()}, call); got.Now.Value.NumVal != 2 {
		t.Errorf("HostFunction.CallSync = %+v", got)
	}

	// Snapshot hooks round-trip and releasing the guard clears it.
	one := hostfunc.NumberValue(1)
	enc, herr := fn.SnapshotHooks().Encode(&one)
	if herr != nil || fn.SnapshotHooks().Decode(enc).NumVal != 1 {
		t.Error("SnapshotHooks round trip failed")
	}
	guard.Release()
	if guard.IsActive() {
		t.Error("SuspendGuard still active after Release")
	}

	// Async host functions report CallTypeAsync.
	var async *ps.HostFunction = hostfunc.NewAsyncHostFunction(func(context.Context, []hostfunc.HostValue, *hostfunc.Call) hostfunc.HostResult {
		return hostfunc.OkResult(hostfunc.StringValue("done"))
	})
	if async.CallType() != hostfunc.CallTypeAsync {
		t.Errorf("async CallType = %d", async.CallType())
	}

	// DurableFunction waits with a DurableCall carrying args.
	var durable *ps.DurableFunction = hostfunc.NewDurableFunction(
		func(_ context.Context, args []hostfunc.HostValue, _ *hostfunc.Call) (any, *hostfunc.HostValue) {
			return len(args), nil
		},
		func(_ context.Context, data any, dc hostfunc.DurableCall) hostfunc.HostResult {
			return hostfunc.OkResult(hostfunc.StringValue(dc.Key() + ":" + strings.Repeat("x", data.(int)+len(dc.Args))))
		},
		func(context.Context, any, hostfunc.DurableCall) {},
	)
	args := []hostfunc.HostValue{hostfunc.NullValue()}
	data, thrown := durable.Start(context.Background(), args, call)
	if thrown != nil {
		t.Fatalf("DurableFunction.Start threw %+v", thrown)
	}
	dc := ps.DurableCall{Call: call, Args: args}
	if res := durable.Wait(context.Background(), data, dc); res.Value.StrVal.String() != "run:7:xx" {
		t.Errorf("DurableFunction.Wait = %+v", res)
	}
	durable.Cancel(context.Background(), data, dc)

	// Namespace resolves paths to functions, durables, or failures.
	var ns *ps.Namespace = hostfunc.NewNamespace(
		func([]hostfunc.HostString) ([]hostfunc.HostString, *hostfunc.HostValue) {
			return []hostfunc.HostString{hostfunc.NewHostString("count")}, nil
		},
		func(path []hostfunc.HostString) ps.Resolved {
			switch {
			case len(path) == 1 && path[0].EqualStr("count"):
				return hostfunc.ResolveFunction(fn)
			case len(path) == 1 && path[0].EqualStr("wait"):
				return hostfunc.ResolveDurable(durable)
			default:
				return hostfunc.ResolveMissing(hostfunc.MissingFailure("nope"))
			}
		},
	)
	keys, kerr := ns.Keys(nil)
	if kerr != nil || len(keys) != 1 || !keys[0].EqualStr("count") {
		t.Errorf("Namespace.Keys = %v, %v", keys, kerr)
	}
	var r ps.Resolved = ns.Resolve([]hostfunc.HostString{hostfunc.NewHostString("count")})
	if r.Kind != hostfunc.ResolvedFunction || r.Function != fn {
		t.Errorf("Resolve(count) = %+v", r)
	}
	if r = ns.Resolve([]hostfunc.HostString{hostfunc.NewHostString("wait")}); r.Kind != hostfunc.ResolvedDurable || r.Durable != durable {
		t.Errorf("Resolve(wait) = %+v", r)
	}
	if r = ns.Resolve(nil); r.Kind != hostfunc.ResolvedMissing || r.Missing.Error() != "nope" {
		t.Errorf("Resolve(nil) = %+v", r)
	}
}

func TestDefaultMaxSourceBytesMatchesCompiler(t *testing.T) {
	// The facade source limit must track the compiler default.
	if ps.DefaultMaxSourceBytes != compiler.DefaultMaxSourceBytes {
		t.Fatalf("DefaultMaxSourceBytes = %d, want compiler.DefaultMaxSourceBytes %d", ps.DefaultMaxSourceBytes, compiler.DefaultMaxSourceBytes)
	}
}

func TestRuntimeOptionAliases(t *testing.T) {
	// NewCompileOptions returns defaults that builders adjust by copy.
	var opts ps.CompileOptions = ps.NewCompileOptions()
	if opts.IsTypescript() || opts.GetLineOffset() != 0 {
		t.Fatalf("NewCompileOptions() = ts=%v off=%d", opts.IsTypescript(), opts.GetLineOffset())
	}
	ts := opts.Typescript(true).LineOffset(3)
	if !ts.IsTypescript() || ts.GetLineOffset() != 3 || opts.IsTypescript() {
		t.Errorf("CompileOptions builders = ts=%v off=%d (orig ts=%v)", ts.IsTypescript(), ts.GetLineOffset(), opts.IsTypescript())
	}
	if ts != psruntime.NewCompileOptions().Typescript(true).LineOffset(3) {
		t.Error("CompileOptions alias differs from runtime.CompileOptions")
	}

	// NewRun keeps an explicit id and copies metadata.
	meta := psruntime.StringData("m")
	var r *ps.Run = ps.NewRun("run-1", meta)
	if r.ID() != "run-1" {
		t.Errorf("Run.ID() = %q", r.ID())
	}
	if got := r.Metadata(); got.Kind != psruntime.DataString {
		t.Errorf("Run.Metadata() = %+v", got)
	}
	if _, measured := r.HeapBytes(); measured {
		t.Error("new Run reported measured heap bytes")
	}
	r.SetHeapBytes(42)
	if b, measured := r.HeapBytes(); !measured || b != 42 {
		t.Errorf("Run.HeapBytes() = %d, %v", b, measured)
	}
	// An empty id is replaced by a generated one.
	if anon := ps.NewRun("", psruntime.NullData()); anon.ID() == "" {
		t.Error("NewRun(\"\") produced empty ID")
	}

	// Translate and its enums interoperate with runtime constants.
	var fns ps.TranslateFunctions = psruntime.TranslateFunctionsSource
	var proms ps.TranslatePromises = psruntime.TranslatePromisesAwait
	tr := ps.Translate{Functions: fns, Promises: proms}
	var rt psruntime.Translate = tr
	if rt.Functions != psruntime.TranslateFunctionsSource || rt.Promises != psruntime.TranslatePromisesAwait {
		t.Errorf("Translate = %+v", rt)
	}
	if (ps.Translate{}) != (psruntime.Translate{Functions: psruntime.TranslateFunctionsError, Promises: psruntime.TranslatePromisesError}) {
		t.Error("zero Translate is not error/error")
	}
}

func TestSnapshotBytesRoundTrip(t *testing.T) {
	// ToBytes and FromBytes round-trip snapshot data.
	state := &snapshot.Snapshot{Data: map[string]any{"format": 4.0, "k": "v"}}
	raw := ps.ToBytes(state)
	if len(raw) == 0 {
		t.Fatal("ToBytes() returned empty bytes")
	}
	back, err := ps.FromBytes(raw)
	if err != nil {
		t.Fatalf("FromBytes() error: %v", err)
	}
	if back.Data["k"] != "v" || back.Data["format"] != 4.0 || len(back.Data) != 2 {
		t.Errorf("FromBytes() = %+v", back.Data)
	}
	if string(ps.ToBytes(back)) != string(raw) {
		t.Error("re-serialized bytes differ")
	}

	// Nil and empty snapshots serialize to nil.
	if ps.ToBytes(nil) != nil || ps.ToBytes(&snapshot.Snapshot{}) != nil {
		t.Error("ToBytes(nil/empty) returned bytes")
	}
}

func TestSnapshotFromBytesInvalid(t *testing.T) {
	// Malformed or non-object input yields a *snapshot.SnapshotError.
	for _, raw := range [][]byte{nil, []byte("not json"), []byte("null"), []byte("[1]")} {
		got, err := ps.FromBytes(raw)
		if err == nil || got != nil {
			t.Errorf("FromBytes(%q) = %v, %v; want error", raw, got, err)
			continue
		}
		var se *snapshot.SnapshotError
		if !errors.As(err, &se) || !strings.HasPrefix(se.Error(), "Invalid snapshot") {
			t.Errorf("FromBytes(%q) error = %v", raw, err)
		}
	}
}

// fakeBody is an HttpBody that yields no chunks.
type fakeBody struct{ cancelled bool }

func (*fakeBody) NextChunk(context.Context) ([]byte, bool, *ps.HostValue) {
	return nil, false, nil
}

func (b *fakeBody) Cancel(ps.HostValue) { b.cancelled = true }

func TestStreamingAliases(t *testing.T) {
	// NewStreamingResponse with a body attaches a stream.
	var body ps.HttpBody = &fakeBody{}
	var resp *ps.StreamingResponse = ps.NewStreamingResponse(200, body)
	if resp.Status != 200 || resp.ResponseType != "default" || !resp.Ok() || !resp.HasBody() {
		t.Errorf("NewStreamingResponse(200) = %s ok=%v body=%v", resp, resp.Ok(), resp.HasBody())
	}
	resp.WithURL("https://example.test/").WithStatusText("OK").WithHeader("a", "b")
	if resp.String() != `StreamingResponse(200 "https://example.test/")` || len(resp.Headers) != 1 {
		t.Errorf("StreamingResponse = %s headers=%v", resp, resp.Headers)
	}
	clone := resp.Clone()
	if !clone.HasBody() || clone.URL != resp.URL {
		t.Errorf("Clone() = %s body=%v", clone, clone.HasBody())
	}

	// A nil body yields a bodyless response.
	empty := ps.NewStreamingResponse(204, nil)
	if empty.HasBody() || !empty.Ok() {
		t.Errorf("NewStreamingResponse(204, nil) body=%v ok=%v", empty.HasBody(), empty.Ok())
	}
	if ps.NewStreamingResponse(404, nil).Ok() {
		t.Error("404 response reported Ok")
	}
}

func TestLocaleProviderAndSnapshotAliases(t *testing.T) {
	// SnapshotEncode and SnapshotDecode aliases interoperate with SnapshotHooks.
	var enc ps.SnapshotEncode = func(v *ps.HostValue) (ps.HostValue, *ps.HostError) { return *v, nil }
	var dec ps.SnapshotDecode = func(v ps.HostValue) ps.HostValue { return v }
	hooks := ps.SnapshotHooks{Encode: enc, Decode: dec}
	val := hostfunc.NumberValue(7)
	encoded, herr := hooks.Encode(&val)
	if herr != nil || hooks.Decode(encoded).NumVal != 7 {
		t.Fatalf("SnapshotHooks round-trip failed: %+v, %v", encoded, herr)
	}

	// LocaleProvider, FallbackLocale, IcuLocale, Numeric constructors, and options.
	var fb ps.LocaleProvider = ps.FallbackLocale{}
	if _, ok := ps.ResolveLocaleProvider(nil).(ps.IcuLocale); !ok {
		t.Fatal("ResolveLocaleProvider(nil) did not return IcuLocale")
	}
	if ps.ResolveLocaleProvider(fb) != fb {
		t.Fatal("ResolveLocaleProvider(fb) did not preserve host provider")
	}

	var opts ps.DateOptions
	var numOpts ps.NumberOptions
	var colOpts ps.CollatorOptions
	if s, err := fb.FormatDate(0, nil, opts); err != nil || s != "1970-01-01T00:00:00.000Z" {
		t.Fatalf("FormatDate(0) = (%q, %v)", s, err)
	}
	if s, err := fb.FormatNumber(ps.NumericNumber(42), nil, numOpts); err != nil || s != "42" {
		t.Fatalf("FormatNumber(42) = (%q, %v)", s, err)
	}
	if s, err := fb.FormatNumber(ps.NumericBigInt("12345678901234567890"), nil, numOpts); err != nil || s != "12345678901234567890" {
		t.Fatalf("FormatNumber(BigInt) = (%q, %v)", s, err)
	}
	if cmp, err := fb.Compare(hostfunc.NewHostString("a"), hostfunc.NewHostString("b"), nil, &colOpts); err != nil || cmp >= 0 {
		t.Fatalf("Compare(a, b) = (%d, %v)", cmp, err)
	}
}

func TestSingleVMFacadeExecution(t *testing.T) {
	// Root isojs.NewProgram executes real JS directly through engine+vm without mock hooks.
	rt := ps.NewRuntime(ps.RuntimeSetup{})
	out, err := ps.NewProgram(rt, ps.Code{Source: `const nums = [1, 2, 3, 4]; nums.reduce((a, b) => a + b, 0)`}, nil).Run()
	if err != nil || out.Err != nil || out.Value != float64(10) {
		t.Fatalf("NewProgram().Run() = %+v, %v; want 10", out, err)
	}

	// Root isojs.NewSession persists real JS state through engine+vm snapshots.
	sess := ps.NewSession(rt, ps.Code{Source: `let count = 3; function inc() { count++; return count; }`}, nil)
	defer sess.Close()
	if initOut := sess.DriveSession(nil); initOut.Err != nil {
		t.Fatalf("session init DriveSession() = %+v", initOut)
	}
	snap, err := sess.SaveSession()
	if err != nil {
		t.Fatalf("SaveSession() error = %v", err)
	}
	restored, err := ps.RestoreSession(rt, &snap)
	if err != nil {
		t.Fatalf("RestoreSession() error = %v", err)
	}
	defer restored.Close()
	if restored.SessionVM() == nil || restored.SessionVM().EngineSession == nil {
		t.Fatal("restored session missing backing EngineSession")
	}
	val, err := restored.SessionVM().EngineSession.Eval("inc()")
	if err != nil || val.Num != 4 {
		t.Fatalf("restored Eval(inc()) = %+v, %v; want 4", val, err)
	}
}
