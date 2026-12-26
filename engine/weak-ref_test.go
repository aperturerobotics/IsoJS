package engine_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// weakModes names the two ways a stressed collection treats what it missed.
var weakModes = []struct {
	name string
	ruin bool
}{{"free", false}, {"ruin", true}}

// newWeakSession returns a session that collects at every safe point past the
// stress gap, and a function that evaluates source and checks its result.
func newWeakSession(t *testing.T, ruin bool) (*engine.Session, func(src, want string)) {
	t.Helper()
	s := engine.NewSessionWithConfig(engine.SessionConfig{Limits: vm.Limits{Collect: true}})
	s.VM().StressCollect(ruin)
	return s, func(src, want string) {
		t.Helper()
		val, err := s.Eval(src)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if got := s.Format(val); got != want {
			t.Fatalf("%s = %s, want %s", src, got, want)
		}
	}
}

// weakChurn is a program that allocates enough garbage for a stressed
// collection.
const weakChurn = "for (let i = 0; i < 3000; i++) ({ i }); 0"

// checkCollected fails t unless s collected and no mark failed, as one does
// when a root reaches a slot that a ruin collection took.
func checkCollected(t *testing.T, s *engine.Session) {
	t.Helper()
	runs, err := s.VM().CollectStats()
	if err != nil {
		t.Fatal(err)
	}
	if runs == 0 {
		t.Fatal("no collection ran")
	}
}

// TestWeakRefSemantics checks the surface of WeakRef and FinalizationRegistry:
// what each accepts, refuses and returns.
func TestWeakRefSemantics(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"deref", `const o = {a: 1}; new WeakRef(o).deref() === o`, "true"},
		{"function target", `const f = () => 1; new WeakRef(f).deref() === f`, "true"},
		{"instanceof", `new WeakRef({}) instanceof WeakRef && new FinalizationRegistry(() => {}) instanceof FinalizationRegistry`, "true"},
		{"tags", `Object.prototype.toString.call(new WeakRef({})) + Object.prototype.toString.call(new FinalizationRegistry(() => {}))`, `"[object WeakRef][object FinalizationRegistry]"`},
		{"arity", `[WeakRef.length, WeakRef.prototype.deref.length, FinalizationRegistry.length, FinalizationRegistry.prototype.register.length, FinalizationRegistry.prototype.unregister.length].join()`, `"1,0,1,2,1"`},
		{"register", `new FinalizationRegistry(() => {}).register({}, 1)`, "undefined"},
		{"unregister", `const r = new FinalizationRegistry(() => {}), a = {}, k = {}; r.register(a, 1, k); r.register(a, 2, k); [r.unregister(k), r.unregister(k), r.unregister({})].join()`, `"true,false,false"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, eval := newWeakSession(t, false)
			eval(c.src, c.want)
		})
	}

	// Each of these throws a TypeError.
	for _, src := range []string{
		"WeakRef({})", "new WeakRef()", "new WeakRef(null)", "new WeakRef(1)", "new WeakRef('s')", "new WeakRef(1n)", "new WeakRef(true)", "new WeakRef(Symbol('s'))",
		"WeakRef.prototype.deref.call({})", "WeakRef.prototype.deref.call(1)", "WeakRef.prototype.deref.call(new WeakMap())",
		"FinalizationRegistry(() => {})", "new FinalizationRegistry()", "new FinalizationRegistry({})",
		"new FinalizationRegistry(() => {}).register(1, 2)", "new FinalizationRegistry(() => {}).register('s', 2)",
		"const o = {}; new FinalizationRegistry(() => {}).register(o, o)",
		"new FinalizationRegistry(() => {}).register({}, 1, 'token')", "new FinalizationRegistry(() => {}).register({}, 1, null)",
		"new FinalizationRegistry(() => {}).unregister()", "new FinalizationRegistry(() => {}).unregister(1)",
		"FinalizationRegistry.prototype.register.call({}, {}, 1)", "FinalizationRegistry.prototype.unregister.call(new WeakRef({}), {})",
	} {
		t.Run(src, func(t *testing.T) {
			_, eval := newWeakSession(t, false)
			eval("(() => { try { "+src+"; return 'no error'; } catch (e) { return e instanceof TypeError ? 'TypeError' : String(e); } })()", `"TypeError"`)
		})
	}
}

// TestWeakRefCollected checks that a WeakRef does not keep its target: once
// nothing else reaches it, deref returns undefined, and the freed slot's next
// object never shows through the old WeakRef.
func TestWeakRefCollected(t *testing.T) {
	for _, mode := range weakModes {
		t.Run(mode.name, func(t *testing.T) {
			// One live target, one dropped and one that only its own value
			// and another WeakRef reach.
			s, eval := newWeakSession(t, mode.ruin)
			eval(`const live = {name: "live"}; const kept = new WeakRef(live); const gone = new WeakRef({name: "gone"});
const loop = (() => { const o = {}; o.self = new WeakRef(o); return new WeakRef(o); })(); 0`, "0")
			eval(weakChurn, "0")
			eval(`[kept.deref() === live, kept.deref().name, gone.deref(), loop.deref()].join()`, `"true,live,,"`)

			// The slots go to new objects, which the old WeakRefs do not see.
			eval(`const next = []; for (let i = 0; i < 3000; i++) next.push({name: "next"}); String(gone.deref())`, `"undefined"`)
			checkCollected(t, s)
		})
	}
}

// TestWeakRefKeptDuringJob checks that a target a job made a WeakRef to, or
// read from one, stays until the job ends, across the collections in it.
func TestWeakRefKeptDuringJob(t *testing.T) {
	for _, mode := range weakModes {
		t.Run(mode.name, func(t *testing.T) {
			// The target outlives a collection in its own job, and an await
			// ends the job.
			s, eval := newWeakSession(t, mode.ruin)
			churn := "for (let i = 0; i < 3000; i++) ({ i });"
			eval("const r = new WeakRef({n: 7}); "+churn+" const first = r.deref()?.n; "+churn+" const second = r.deref()?.n; await null; "+churn+" [first, second, r.deref()].join()", `"7,7,"`)
			checkCollected(t, s)
		})
	}
}

// TestFinalizationCleanup checks which registrations run their cleanup once
// their targets are collected, and what the callback receives.
func TestFinalizationCleanup(t *testing.T) {
	for _, mode := range weakModes {
		t.Run(mode.name, func(t *testing.T) {
			// Register a live target, two dropped ones, one unregistered by a
			// live token and one whose token is dropped as well.
			s, eval := newWeakSession(t, mode.ruin)
			eval(`const seen = []; const live = {}, token = {};
const registry = new FinalizationRegistry((held) => { seen.push(held.id); if (held.id === "a") throw new Error("cleanup failed"); });
registry.register(live, {id: "live"}, live);
registry.register({}, {id: "a"});
registry.register({}, {id: "b"}, {});
registry.register({}, {id: "unregistered"}, token);
registry.unregister(token)`, "true")

			// The callbacks run as a job, and an error in one stops no other.
			eval(weakChurn, "0")
			eval("await null; await null; seen.join()", `"a,b"`)
			eval(weakChurn, "0")
			eval("await null; [seen.join(), registry.unregister(live), registry.unregister(live)].join()", `"a,b,true,false"`)
			checkCollected(t, s)
		})
	}
}

// TestFinalizationUnregisterCollected checks that a live token unregisters a
// target that was collected but whose cleanup has not run, here from the
// callback of an earlier one, and that the token then has nothing left.
func TestFinalizationUnregisterCollected(t *testing.T) {
	for _, mode := range weakModes {
		t.Run(mode.name, func(t *testing.T) {
			// The first callback unregisters the second and fourth targets.
			s, eval := newWeakSession(t, mode.ruin)
			eval(`const seen = [], token = {};
const registry = new FinalizationRegistry((held) => {
	seen.push(held);
	if (held === "a") seen.push(registry.unregister(token), registry.unregister(token));
});
registry.register({}, "a"); registry.register({}, "b", token); registry.register({}, "c"); registry.register({}, "d", token); 0`, "0")
			eval(weakChurn, "0")
			eval("await null; await null; seen.join()", `"a,true,false,c"`)

			// The token serves again, and has nothing once its cleanup ran.
			eval(`registry.register({}, "e", token); 0`, "0")
			eval(weakChurn, "0")
			eval("await null; await null; [seen.join(), registry.unregister(token)].join()", `"a,true,false,c,e,false"`)
			checkCollected(t, s)
		})
	}
}

// TestFinalizationReentrant checks a callback that registers new targets,
// drops them and allocates enough to collect: each gets one call, in order,
// and none runs inside another.
func TestFinalizationReentrant(t *testing.T) {
	for _, mode := range weakModes {
		t.Run(mode.name, func(t *testing.T) {
			s, eval := newWeakSession(t, mode.ruin)
			eval(`const seen = [], calls = {open: 0, most: 0};
const registry = new FinalizationRegistry((n) => {
	calls.most = Math.max(calls.most, ++calls.open);
	seen.push(n);
	if (n < 5) registry.register({}, n + 1);
	for (let i = 0; i < 3000; i++) ({ i });
	calls.open--;
});
registry.register({}, 0); 0`, "0")
			for range 7 {
				eval("for (let i = 0; i < 3000; i++) ({ i }); await null; await null; 0", "0")
			}
			eval("[seen.join(), calls.most].join(';')", `"0,1,2,3,4,5;1"`)
			checkCollected(t, s)
		})
	}
}

// TestFinalizationManyRegistrations registers and unregisters enough targets
// to compact the registry many times, and checks that each cleanup runs once.
func TestFinalizationManyRegistrations(t *testing.T) {
	s, eval := newWeakSession(t, false)
	eval(`const seen = new Set(), calls = [], kept = [];
const registry = new FinalizationRegistry((n) => { seen.add(n); calls.push(n); });
for (let i = 0; i < 20000; i++) {
	const o = {i};
	registry.register(o, i, o);
	if (i % 4 === 0) registry.unregister(o);
	if (i % 1000 === 1) kept.push(o);
	if (i % 500 === 0) await null;
}
0`, "0")
	eval(weakChurn, "0")

	// A quarter was unregistered and twenty targets are still held.
	eval("await null; await null; [seen.size, calls.length].join()", `"14980,14980"`)
	eval("kept.every((o) => registry.unregister(o))", "true")
	eval(weakChurn, "0")
	eval("await null; calls.length", "14980")
	checkCollected(t, s)
}

// goScriptPointers is the address table of GoScript's gs/builtin/varRef.ts,
// which every compiled plugin runs as it loads.
const goScriptPointers = `
export const pointerAddressStride = 0x100000000
const pointerAddresses = new WeakMap<object, number>()
const addressObjects = new globalThis.Map<number, WeakRef<object>>()
const addressCleanup = new FinalizationRegistry<number>((address) => {
  addressObjects.delete(address)
})
const fieldReferences = new WeakMap<
  object,
  globalThis.Map<PropertyKey, unknown>
>()
let nextPointerAddress = 1

export function pointerAddress(value: object): number {
  let address = pointerAddresses.get(value)
  if (address === undefined) {
    address = nextPointerAddress * pointerAddressStride
    nextPointerAddress++
    pointerAddresses.set(value, address)
    addressObjects.set(address, new WeakRef(value))
    addressCleanup.register(value, address)
  }
  return address
}

export function objectAtAddress(address: number): object | undefined {
  return addressObjects.get(address)?.deref()
}

export function tableSize(): number {
  return addressObjects.size
}
`

// TestGoScriptPointerTable loads the address table of GoScript as a plugin
// does, takes the address of many objects, and checks that the table keeps the
// live one and forgets the rest.
func TestGoScriptPointerTable(t *testing.T) {
	for _, mode := range weakModes {
		t.Run(mode.name, func(t *testing.T) {
			// A plugin that yields between bursts, as goroutines do.
			s := engine.NewSessionWithConfig(engine.SessionConfig{
				DefineGlobalThis: true,
				Limits:           vm.Limits{Collect: true},
				ModuleResolver: func(referrer, specifier string) (engine.ModuleSource, error) {
					id := engine.ResolvePathSpecifier(referrer, specifier)
					if id == "/varRef.ts" {
						return engine.ModuleSource{ID: id, Source: goScriptPointers, TypeScript: true}, nil
					}
					return engine.ModuleSource{ID: id, Source: `
import { pointerAddress, objectAtAddress, tableSize } from "./varRef.ts";
const live = { name: "live" };
const address = pointerAddress(live);
let dropped = 0;
for (let burst = 0; burst < 20; burst++) {
	for (let i = 0; i < 500; i++) dropped = pointerAddress({ i });
	await null;
}
for (let i = 0; i < 20000; i++) ({ i });
await null;
await null;
export const result = [objectAtAddress(address) === live, pointerAddress(live) === address, objectAtAddress(dropped), tableSize()].join();
`}, nil
				},
			})
			s.VM().StressCollect(mode.ruin)
			ns, err := s.ImportModule(context.Background(), "/plugin.js")
			if err != nil {
				t.Fatal(err)
			}

			// Only the live object's entry is left.
			got, err := s.VM().Get(ns.Obj(), s.VM().Atoms.Intern("result"))
			if err != nil {
				t.Fatal(err)
			}
			if text, want := s.Format(got), `"true,true,,1"`; text != want {
				t.Fatalf("result = %s, want %s", text, want)
			}
			checkCollected(t, s)
		})
	}
}

// TestWeakRefSnapshot checks that a restored session has the WeakRefs and
// registrations of the saved one, that a target only a WeakRef reached is gone
// from both, and that a cleanup still due runs after the restore.
func TestWeakRefSnapshot(t *testing.T) {
	// Save with one live target, one dropped and no collection since.
	config := engine.SessionConfig{Limits: vm.Limits{Collect: true}}
	s := engine.NewSessionWithConfig(config)
	if _, err := s.Eval(`const live = {name: "live"}; const kept = new WeakRef(live); const gone = new WeakRef({name: "gone"});
const seen = [], token = {}; const registry = new FinalizationRegistry((held) => { seen.push(held); });
registry.register(live, "live", token); registry.register({}, "dropped"); 0`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Eval("0"); err != nil {
		t.Fatal(err)
	}
	blob, err := s.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}

	// Restore into a new session and collect there.
	restored := engine.NewSessionWithConfig(config)
	if err := restored.RestoreSnapshot(blob); err != nil {
		t.Fatal(err)
	}
	restored.VM().StressCollect(true)
	for _, c := range []struct{ src, want string }{
		{"[kept.deref() === live, kept.deref().name, gone.deref()].join()", `"true,live,"`},
		{weakChurn, "0"},
		{"await null; await null; seen.join()", `"dropped"`},
		{"[registry.unregister(token), registry.unregister(token)].join()", `"true,false"`},
	} {
		val, err := restored.Eval(c.src)
		if err != nil {
			t.Fatalf("%s: %v", c.src, err)
		}
		if got := restored.Format(val); got != c.want {
			t.Fatalf("%s = %s, want %s", c.src, got, c.want)
		}
	}
	checkCollected(t, restored)
}

// newReadyCleanups returns a session with n dead registrations whose cleanup
// job is queued. Each will run callback, the source of a function, which may
// call the native step; the count is of those calls, and step gets it.
func newReadyCleanups(t *testing.T, n int, callback string, step func(s *engine.Session, call int)) (*engine.Session, *int) {
	// The native counts its calls.
	t.Helper()
	calls := new(int)
	s := engine.NewSessionWithConfig(engine.SessionConfig{Limits: vm.Limits{Collect: true}})
	s.SetGlobal("step", s.RegisterNative("step", func(*vm.Vm, vm.Value, []vm.Value) vm.Res {
		*calls++
		step(s, *calls)
		return vm.Ok(vm.UndefValue())
	}))

	// Register the targets, then collect them as the turn's last work, so the
	// next turn starts with the job.
	for _, src := range []string{
		"const registry = new FinalizationRegistry(" + callback + "); 0",
		fmt.Sprintf("for (let i = 0; i < %d; i++) registry.register({}, i); 0", n),
	} {
		if _, err := s.Eval(src); err != nil {
			t.Fatal(err)
		}
	}
	s.VM().StressCollect(false)
	if _, err := s.Eval(weakChurn); err != nil {
		t.Fatal(err)
	}
	if *calls != 0 {
		t.Fatalf("%d cleanups ran before the run under test", *calls)
	}
	return s, calls
}

// TestFinalizationCleanupStops checks that an interrupt and each limit stop a
// cleanup job between two of its many callbacks.
func TestFinalizationCleanupStops(t *testing.T) {
	const n = 2000

	// An interrupt stops it at once and keeps the rest for a later run.
	t.Run("Interrupt", func(t *testing.T) {
		s, calls := newReadyCleanups(t, n, "() => { step(); }", func(s *engine.Session, call int) {
			if call == 3 {
				s.Interrupt()
			}
		})
		if _, err := s.Eval("await null; await null; 0"); err == nil || !strings.Contains(err.Error(), "interrupted") {
			t.Fatalf("interrupted run = %v, want an interruption", err)
		}
		if *calls != 3 {
			t.Fatalf("%d cleanups ran, want 3", *calls)
		}
		for _, src := range []string{weakChurn, "await null; await null; 0"} {
			if _, err := s.Eval(src); err != nil {
				t.Fatal(err)
			}
		}
		if *calls != n {
			t.Errorf("%d cleanups ran in all, want %d", *calls, n)
		}
	})

	// The step cap counts callbacks that take no step of their own.
	t.Run("MaxSteps", func(t *testing.T) {
		s, _ := newReadyCleanups(t, n, "() => {}", func(*engine.Session, int) {})
		steps := uint64(500)
		s.VM().Limits.MaxSteps = &steps
		if _, err := s.Eval("await null; await null; 0"); err == nil || !strings.Contains(err.Error(), "more than 500 steps") {
			t.Fatalf("run past the step cap = %v, want the step limit", err)
		}
	})

	// Both clocks are read before each callback, so slow ones cannot pass them.
	ms := uint64(50)
	for name, c := range map[string]struct {
		limits vm.Limits
		want   string
	}{
		"TimeoutMS": {vm.Limits{Collect: true, TimeoutMS: &ms}, "timed out"},
		"SliceMS":   {vm.Limits{Collect: true, SliceMS: &ms}, "without awaiting"},
	} {
		t.Run(name, func(t *testing.T) {
			s, calls := newReadyCleanups(t, n, "() => { step(); }", func(*engine.Session, int) { time.Sleep(time.Millisecond) })
			s.VM().Limits = c.limits
			if _, err := s.Eval("await null; await null; 0"); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("slow cleanups = %v, want %q", err, c.want)
			}
			if *calls > int(ms) {
				t.Errorf("%d cleanups of 1 ms ran in %d ms", *calls, ms)
			}
		})
	}
}

// TestFinalizationLastCleanupStops checks that an interrupt or a limit met
// inside the only callback of the last job is the run's error, though no later
// callback or job is left to meet it.
func TestFinalizationLastCleanupStops(t *testing.T) {
	steps, ms := uint64(5000), uint64(50)
	for _, c := range []struct {
		name      string
		interrupt bool
		limits    vm.Limits
		want      string
	}{
		{"Interrupt", true, vm.Limits{Collect: true}, "interrupted"},
		{"MaxSteps", false, vm.Limits{Collect: true, MaxSteps: &steps}, "more than 5000 steps"},
		{"TimeoutMS", false, vm.Limits{Collect: true, TimeoutMS: &ms}, "timed out"},
	} {
		t.Run(c.name, func(t *testing.T) {
			// The callback never returns by itself.
			s, calls := newReadyCleanups(t, 1, "() => { step(); for (;;) {} }", func(s *engine.Session, _ int) {
				if c.interrupt {
					s.Interrupt()
				}
			})
			s.VM().Limits = c.limits

			// The program waits forever, so the cleanup job is the last one.
			if _, err := s.Eval("await new Promise(() => {}); 0"); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("run = %v, want %q", err, c.want)
			}
			if *calls != 1 {
				t.Errorf("%d cleanups ran, want 1", *calls)
			}
		})
	}
}

// TestFinalizationRegisterMetersHeap checks that registering one object again
// and again, which makes no object, still reaches the heap limit.
func TestFinalizationRegisterMetersHeap(t *testing.T) {
	for _, collect := range []bool{false, true} {
		t.Run(fmt.Sprintf("collect=%v", collect), func(t *testing.T) {
			// Two million entries are far past the limit, and end the loop
			// if the limit does not.
			limit := uint64(4_000_000)
			s := engine.NewSessionWithConfig(engine.SessionConfig{Limits: vm.Limits{Collect: collect, MaxHeapBytes: &limit}})
			_, err := s.Eval("const r = new FinalizationRegistry(() => {}), o = {}; for (let i = 0; i < 2000000; i++) r.register(o, 1, o); 0")
			if err == nil || !strings.Contains(err.Error(), "memory limit") {
				t.Fatalf("endless registrations = %v, want the memory limit", err)
			}

			// It stopped near the limit, not at the end of the loop.
			if debt := s.VM().HeapMeter.Debt; debt > 3*limit {
				t.Errorf("the run ended with %d bytes charged under a limit of %d", debt, limit)
			}
		})
	}

	// Registrations that are dropped again count as garbage.
	limit := uint64(4_000_000)
	s := engine.NewSessionWithConfig(engine.SessionConfig{Limits: vm.Limits{Collect: true, MaxHeapBytes: &limit}})
	if _, err := s.Eval("const r = new FinalizationRegistry(() => {}), o = {}; for (let i = 0; i < 500000; i++) { r.register(o, 1, o); r.unregister(o); } 0"); err != nil {
		t.Errorf("registrations dropped at once: %v", err)
	}
}
