package engine_test

import (
	"context"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/core"
	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// TestSessionCollectsUnderStress runs REPL turns, a program awaiting host
// calls, and a crossing that runs toJSON with a collection in ruin mode at
// every safe point that allocated, so a value the session keeps only in a Go
// local shows as a wrong result or a failed mark.
func TestSessionCollectsUnderStress(t *testing.T) {
	// A session with the collector on, stressed, and one async host call.
	s := engine.NewSessionWithConfig(engine.SessionConfig{Limits: vm.Limits{Collect: true}})
	s.SetGlobal("echo", s.NewAsyncFunc("echo", func(_ context.Context, args []any) (any, error) {
		return args[0], nil
	}))
	s.VM().StressCollect(true)
	eval := func(src, want string) {
		t.Helper()
		val, err := s.Eval(src)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if got := s.Format(val); got != want {
			t.Fatalf("%s = %s, want %s", src, got, want)
		}
	}

	// Declared names survive turns while each turn drops garbage.
	eval(`const xs = []; for (let i = 0; i < 300; i++) xs.push({i, s: "v" + i}); xs.length`, "300")
	eval(`for (let i = 0; i < 300; i++) ({junk: [i]}); xs.map(o => o.s).join("").length`, "1090")

	// Awaited host results and the values held across each await survive.
	val, err := s.ExecuteProgram(context.Background(), `const parts = [];
for (let i = 0; i < 20; i++) { const r = await echo("p" + i); for (let j = 0; j < 20; j++) ({j}); parts.push(r); }
parts.join(",").length`)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Format(val); got != "69" {
		t.Fatalf("awaited program = %s, want 69", got)
	}

	// A crossing that runs toJSON, which allocates, keeps what it walks even
	// when an embedder that opted in with HostSafe calls it.
	val, err = s.Eval(`({big: {toJSON() { const t = []; for (let i = 0; i < 5000; i++) t.push({i}); return "ok" + t.length; }}, name: "n" + 1})`)
	if err != nil {
		t.Fatal(err)
	}
	var h core.HostValue
	before, _ := s.VM().CollectStats()
	s.VM().HostSafe(func() { h, err = engine.CrossResult(s.VM(), val, nil) })
	if err != nil {
		t.Fatal(err)
	}
	if after, _ := s.VM().CollectStats(); after != before {
		t.Fatal("a collection ran inside the crossing")
	}
	for key, want := range map[string]string{"name": "n1", "big": "ok5000"} {
		if f, _ := h.Field(key); func() string { s, _ := f.AsStr(); return s }() != want {
			t.Errorf("crossed %s = %v, want %q", key, f, want)
		}
	}

	// Collections ran, and none reached a ruined slot.
	runs, err := s.VM().CollectStats()
	if err != nil {
		t.Fatal(err)
	}
	if runs == 0 {
		t.Fatal("no collection ran")
	}
}

// TestSessionChurnPastObjectLimit runs a REPL turn that allocates more
// objects than the VM's object limit, which completes only when the
// collector frees and reuses what the loop drops.
func TestSessionChurnPastObjectLimit(t *testing.T) {
	s := engine.NewSessionWithConfig(engine.SessionConfig{Limits: vm.Limits{Collect: true}})
	val, err := s.Eval(`let n = 0; for (let i = 0; i < 2500000; i++) { const o = {i}; n += o.i & 1; } n`)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Format(val); got != "1250000" {
		t.Fatalf("churn = %s, want 1250000", got)
	}
	if live := s.VM().Heap.Live(); live >= vm.MaxObjects/2 {
		t.Errorf("live objects after churn = %d", live)
	}
}

// TestCollectInNativeCallLoop checks that a loop whose every iteration calls
// a native reaches its back-edge safe point while a collection is wanted:
// the native's fuel refills the step budget, which would otherwise keep the
// back-edge from ever seeing it run out.
func TestCollectInNativeCallLoop(t *testing.T) {
	// Stress the collector, then run a loop of pushes.
	s := engine.NewSessionWithConfig(engine.SessionConfig{Limits: vm.Limits{Collect: true}})
	s.VM().StressCollect(false)
	before, _ := s.VM().CollectStats()
	val, err := s.Eval(`const t = []; for (let i = 0; i < 5000; i++) t.push({i}); t.length`)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Format(val); got != "5000" {
		t.Fatalf("loop = %s, want 5000", got)
	}
	runs, err := s.VM().CollectStats()
	if err != nil {
		t.Fatal(err)
	}
	if runs-before < 50 {
		t.Errorf("the loop collected %d times, want one per few iterations", runs-before)
	}
}

// TestSessionHeapLimitMeasuresLive checks that with the collector on the
// heap limit applies to what is still reachable: a loop that drops what it
// allocates runs far past the limit, and one that keeps it still fails.
func TestSessionHeapLimitMeasuresLive(t *testing.T) {
	// Churn ten times the limit in garbage, then keep past it.
	limit := uint64(2_000_000)
	s := engine.NewSessionWithConfig(engine.SessionConfig{Limits: vm.Limits{Collect: true, MaxHeapBytes: &limit}})
	val, err := s.Eval(`let n = 0; for (let i = 0; i < 300000; i++) { const o = {i, a: [i, i]}; n += o.a[1] & 1; } n`)
	if err != nil {
		t.Fatalf("churn: %v", err)
	}
	if got := s.Format(val); got != "150000" {
		t.Fatalf("churn = %s, want 150000", got)
	}
	if debt := s.VM().HeapMeter.Debt; debt > limit {
		t.Errorf("debt after churn = %d, above the limit", debt)
	}
	_, err = s.Eval(`const keep = []; while (true) keep.push({a: [keep.length]});`)
	if err == nil || !strings.Contains(err.Error(), "memory limit") {
		t.Fatalf("a heap kept past the limit = %v, want the memory limit", err)
	}
}

// TestHeapLimitCheckedAtCharge checks that debt past the heap limit ends
// the run at the next budget check rather than at the end of the step
// budget, which a short loop of large allocations never reaches.
func TestHeapLimitCheckedAtCharge(t *testing.T) {
	limit := uint64(2_000_000)
	s := engine.NewSessionWithConfig(engine.SessionConfig{Limits: vm.Limits{MaxHeapBytes: &limit}})
	_, err := s.Eval(`let n = 0; for (let i = 0; i < 100; i++) n += new Uint8Array(65536).length; n`)
	if err == nil || !strings.Contains(err.Error(), "memory limit") {
		t.Fatalf("100 typed arrays of 64 KiB under a 2 MB limit = %v, want the memory limit", err)
	}
}
