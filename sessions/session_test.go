package sessions

import (
	"testing"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

func TestSessionEvalCallAndSnapshot(t *testing.T) {
	// Start a real engine-backed session and invoke exported JS functions.
	s, _, err := StartSession(`
		let counter = 10;
		function bump(n) {
			counter += n;
			return counter;
		}
	`, engine.SessionConfig{})
	if err != nil {
		t.Fatalf("StartSession() error = %v", err)
	}
	defer s.Close()

	val, err := s.Call("bump", Num(5))
	if err != nil {
		t.Fatalf("Call(bump) error = %v", err)
	}
	if n, ok := val.AsFloat64(); !ok || n != 15 {
		t.Fatalf("Call(bump, 5) = %v, %v; want 15", n, ok)
	}

	// Save and restore into a brand new session and prove state survived.
	snap, err := s.Save()
	if err != nil || len(snap) == 0 {
		t.Fatalf("Save() = %d bytes, %v", len(snap), err)
	}
	restored, err := RestoreSession(snap, engine.SessionConfig{})
	if err != nil {
		t.Fatalf("RestoreSession() error = %v", err)
	}
	defer restored.Close()

	val, err = restored.Call("bump", Num(7))
	if err != nil {
		t.Fatalf("restored Call(bump) error = %v", err)
	}
	if n, ok := val.AsFloat64(); !ok || n != 22 {
		t.Fatalf("restored Call(bump, 7) = %v, %v; want 22", n, ok)
	}

	// Calling a missing function returns a ThrownError carrying a JS TypeError.
	if _, err := restored.Call("doesNotExist"); err == nil {
		t.Fatal("Call(doesNotExist) succeeded, want error")
	} else if _, ok := ThrownVal(err); !ok {
		t.Fatalf("expected ThrownError, got %T: %v", err, err)
	}

	// HeapStats reflects the real underlying vm.Vm.
	if stats := restored.HeapStats(); stats.Objects == 0 {
		t.Fatalf("HeapStats().Objects = 0, want > 0")
	}
}

func TestSessionCallRootsReturnAcrossRunJobsUnderStressGC(t *testing.T) {
	// A returned fresh object must stay rooted while queued allocating microtasks run under StressCollect(true).
	s, _, err := StartSession(`
		function makeAndQueue() {
			Promise.resolve().then(() => {
				for (let i = 0; i < 300; i++) {
					({ noise: "x" + i, pair: [i, i + 1] });
				}
			});
			return { tag: "fresh-return", n: 99 };
		}
	`, engine.SessionConfig{Limits: vm.Limits{Collect: true}})
	if err != nil {
		t.Fatalf("StartSession() error = %v", err)
	}
	defer s.Close()

	s.VM().StressCollect(true)
	val, err := s.Call("makeAndQueue")
	if err != nil {
		t.Fatalf("Call(makeAndQueue) error = %v", err)
	}
	if _, gcErr := s.VM().CollectStats(); gcErr != nil {
		t.Fatalf("CollectStats() error = %v", gcErr)
	}

	// Read back properties from the returned object to confirm it was not ruined.
	ctx := NewHostCtx(s.EngineSession(), nil)
	tag, err := ctx.Get(val, "tag")
	if err != nil {
		t.Fatalf("Get(tag) error = %v", err)
	}
	if txt, ok := ctx.Text(tag); !ok || txt != "fresh-return" {
		t.Fatalf("tag = %q (%v), want fresh-return", txt, ok)
	}
}

func TestSessionCallResetsBudgetsPerTurn(t *testing.T) {
	// Repeated Call invocations each get a fresh MaxSteps budget via StartRun.
	maxSteps := uint64(500)
	s, _, err := StartSession(`
		function spin(n) {
			let sum = 0;
			for (let i = 0; i < n; i++) {
				sum += i;
			}
			return sum;
		}
	`, engine.SessionConfig{Limits: vm.Limits{MaxSteps: &maxSteps}})
	if err != nil {
		t.Fatalf("StartSession() error = %v", err)
	}
	defer s.Close()

	// Five calls of 150 iterations exceed 500 cumulative steps and must all succeed.
	for i := range 5 {
		val, err := s.Call("spin", Num(150))
		if err != nil {
			t.Fatalf("Call %d failed under fresh step budget: %v", i, err)
		}
		if n, ok := val.AsFloat64(); !ok || n != 11175 {
			t.Fatalf("Call %d = %v (%v), want 11175", i, n, ok)
		}
	}

	// A single call past the per-turn cap must still be stopped.
	if _, err := s.Call("spin", Num(2000)); err == nil {
		t.Fatal("spin(2000) succeeded, want MaxSteps failure")
	}
}
