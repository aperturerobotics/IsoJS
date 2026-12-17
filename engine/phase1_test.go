package engine_test

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

func TestPhase1BuiltinsAndConfinement(t *testing.T) {
	var stdout, stderr bytes.Buffer
	s := engine.NewSessionWithConfig(engine.SessionConfig{
		Stdout:         &stdout,
		Stderr:         &stderr,
		OmitGlobalThis: true,
	})

	cases := []struct {
		name string
		code string
		want string
	}{
		{"no_globalThis", `typeof globalThis`, `"undefined"`},
		{"hasOwnProperty", `Object.prototype.hasOwnProperty.call({a: 1}, "a") && !Object.prototype.hasOwnProperty.call({a: 1}, "b")`, "true"},
		{"fn_bind", `const add = function(a, b) { return this.x + a + b; }; add.bind({x: 10}, 5)(7)`, "22"},
		{"fn_call_apply", `const f = function(a, b) { return this.v + a * b; }; f.call({v: 1}, 2, 3) + f.apply({v: 2}, [3, 4])`, "21"},
		{"padEnd_padStart", `"hi".padEnd(5, ".") + "|" + "7".padStart(3, "0")`, `"hi...|007"`},
		{"number_radix36", `(1295).toString(36)`, `"zz"`},
		{"math_random", `const r = Math.random(); r >= 0 && r < 1`, "true"},
		{"date_instance", `const d = new Date(1700000000000); d instanceof Date && d.getTime() === 1700000000000`, "true"},
		{"regexp_instance", `const r1 = new RegExp("abc", "i"); const r2 = /xyz/g; r1 instanceof RegExp && r2 instanceof RegExp && r1.source === "abc" && r2.flags === "g" && r1.test("ABC")`, "true"},
		{"weakmap", `const wm = new WeakMap(); const k = {}; wm.set(k, 42); wm.has(k) && wm.get(k) === 42`, "true"},
		{"uint8array_textcodec", `const enc = new TextEncoder(); const dec = new TextDecoder(); const b = enc.encode("isojs"); b instanceof Uint8Array && b.length === 5 && dec.decode(b) === "isojs"`, "true"},
		{"map_set_iterable", `const m = new Map([["a", 1], ["b", 2]]); const st = new Set([10, 20]); let sum = 0; for (const [, v] of m) sum += v; for (const x of st) sum += x; sum`, "33"},
		{"error_stack", `const e = new TypeError("boom"); e.name === "TypeError" && e.message === "boom" && typeof e.stack === "string"`, "true"},
		{"es6_class_methods", `class Box { constructor(v) { this.v = v; } get() { return this.v * 2; } } new Box(21).get()`, "42"},
		{"call_spread", `const sum = (a, b, c) => a + b + c; const wrap = (...xs) => sum(...xs); wrap(10, 20, 12)`, "42"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			val, err := s.Eval(tc.code)
			if err != nil {
				t.Fatalf("Eval(%s) failed: %v", tc.code, err)
			}
			got := s.Format(val)
			if got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}

	// Separate stdout vs stderr routing.
	if _, err := s.Eval(`console.log("out-line"); console.error("err-line");`); err != nil {
		t.Fatalf("console eval failed: %v", err)
	}
	if !strings.Contains(stdout.String(), "out-line") || strings.Contains(stdout.String(), "err-line") {
		t.Fatalf("unexpected stdout: %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "err-line") || strings.Contains(stderr.String(), "out-line") {
		t.Fatalf("unexpected stderr: %q", stderr.String())
	}
}

func TestPhase1AsyncPromiseAllConcurrency(t *testing.T) {
	s := engine.NewSessionWithConfig(engine.SessionConfig{})
	s.SetGlobal("slowEcho", s.NewAsyncFunc("slowEcho", func(ctx context.Context, args []any) (any, error) {
		select {
		case <-time.After(35 * time.Millisecond):
			return args[0], nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}))

	start := time.Now()
	val, err := s.EvalRawContext(context.Background(), `return (async () => {
		const res = await Promise.all([slowEcho("a"), slowEcho("b"), slowEcho("c"), slowEcho("d")]);
		return res.join(",");
	})();`)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Promise.all failed: %v", err)
	}
	if got := s.Format(val); got != `"a,b,c,d"` {
		t.Fatalf("got %s, want \"a,b,c,d\"", got)
	}
	// 4 x 35ms sequential would take >= 140ms; concurrent should finish well under 110ms.
	if elapsed > 120*time.Millisecond {
		t.Fatalf("Promise.all did not run concurrently: elapsed %v", elapsed)
	}
}

func TestPhase1ContextInterruptBusyLoop(t *testing.T) {
	s := engine.NewSessionWithConfig(engine.SessionConfig{})
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := s.EvalRawContext(ctx, `let x = 0; while (true) { x++; } return x;`)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected busy loop to be interrupted")
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("interrupt took too long: %v (err=%v)", elapsed, err)
	}
}

func TestPhase1ReentrantEvalModule(t *testing.T) {
	s := engine.NewSessionWithConfig(engine.SessionConfig{})
	s.SetGlobal("__eval_inner", s.RegisterNative("__eval_inner", func(v *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		src, _ := v.ToString(args[0])
		val, err := s.EvalModule(src)
		if err != nil {
			return vm.ErrRes(v.TypeError(err.Error()))
		}
		return vm.Ok(val)
	}))
	s.SetGlobal("asyncDouble", s.NewAsyncFunc("asyncDouble", func(_ context.Context, args []any) (any, error) {
		n, _ := args[0].(float64)
		return n * 2, nil
	}))

	val, err := s.EvalRawContext(context.Background(), `return (async () => {
		const inner = await __eval_inner("return (async () => { return await asyncDouble(21); })();");
		return inner + 1;
	})();`)
	if err != nil {
		t.Fatalf("reentrant EvalModule failed: %v", err)
	}
	if got := s.Format(val); got != "43" {
		t.Fatalf("got %s, want 43", got)
	}
}

func TestPhase1SnapshotRestore(t *testing.T) {
	makeSession := func() *engine.Session {
		s := engine.NewSessionWithConfig(engine.SessionConfig{OmitGlobalThis: true})
		s.SetGlobal("__env", vm.ObjValue(s.VM().NewObject()))
		s.SetGlobal("hostAdd", s.RegisterNative("hostAdd", func(v *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
			a, _ := v.ToNumber(args[0])
			b, _ := v.ToNumber(args[1])
			return vm.Ok(vm.NumValue(a + b))
		}))
		return s
	}

	s1 := makeSession()
	_, err := s1.EvalRawContext(context.Background(), `
		const makeCounter = (start) => {
			let n = start;
			return (step) => { n += step; return n; };
		};
		__env.counter = makeCounter(10);
		__env.map = new Map([["k", 7]]);
		__env.set = new Set([3, 4]);
		__env.wkey = {};
		__env.weak = new WeakMap([[__env.wkey, 9]]);
		__env.wset = new WeakSet([__env.wkey]);
		__env.bytes = new Uint8Array([1, 2, 3]);
		__env.keys = { [Symbol.iterator]: 'sym', ['Symbol.iterator']: 'str' };
		__env.when = new Date(Date.UTC(2021, 11, 31, 23, 59, 58, 7));
		__env.arrow = ({ v: 6, m() { return () => this.v; } }).m();
		__env.callMissing = () => { const o = {}; try { o.missing(); } catch (e) { return e.message; } };
		return __env.counter(5);
	`)
	if err != nil {
		t.Fatalf("setup eval failed: %v", err)
	}

	blob, err := s1.SaveSnapshot()
	if err != nil {
		t.Fatalf("SaveSnapshot failed: %v", err)
	}

	s2 := makeSession()
	if err := s2.RestoreSnapshot(blob); err != nil {
		t.Fatalf("RestoreSnapshot failed: %v", err)
	}

	val, err := s2.EvalRawContext(context.Background(), `
		return hostAdd(__env.counter(2), __env.map.get("k") + (__env.set.has(4) ? 1 : 0) + __env.bytes[2]);
	`)
	if err != nil {
		t.Fatalf("post-restore eval failed: %v", err)
	}
	// counter: 10+5=15, then +2=17; map.get("k")=7; set.has(4)=1; bytes[2]=3 => 17+11=28.
	if got := s2.Format(val); got != "28" {
		t.Fatalf("got %s, want 28", got)
	}

	// A WeakMap and WeakSet keep their entries and their kinds.
	val, err = s2.EvalRawContext(context.Background(), `
		return [__env.weak.get(__env.wkey), __env.wset.has(__env.wkey), Object.prototype.toString.call(__env.weak)].join();
	`)
	if err != nil {
		t.Fatalf("post-restore weak eval failed: %v", err)
	}
	if got := s2.Format(val); got != `"9,true,[object WeakMap]"` {
		t.Fatalf("weak tables after restore = %s", got)
	}

	// Symbol keys keep their reserved atoms across the restore, apart from a
	// string key with the same text, both for stored and newly interned keys.
	val, err = s2.EvalRawContext(context.Background(), `
		const k = __env.keys, o = { ['Symbol.toStringTag']: 1 };
		return [k[Symbol.iterator], k['Symbol.iterator'], o[Symbol.toStringTag], String(Symbol.iterator)].join();
	`)
	if err != nil {
		t.Fatalf("post-restore symbol eval failed: %v", err)
	}
	if got := s2.Format(val); got != `"sym,str,,Symbol(Symbol.iterator)"` {
		t.Fatalf("symbol keys after restore = %s", got)
	}

	// A restored closure keeps its source text, length and callee names, a
	// native its length, and a function of a later program its own text.
	val, err = s2.EvalRawContext(context.Background(), `
		const later = (a, b) => a;
		return [__env.counter.toString(), __env.counter.length, Math.max.length, later.toString(), __env.arrow.call({ v: 0 }), __env.callMissing()].join('|');
	`)
	if err != nil {
		t.Fatalf("post-restore function text eval failed: %v", err)
	}
	if got := s2.Format(val); got != `"(step) => { n += step; return n; }|1|2|(a, b) => a|6|o.missing is not a function."` {
		t.Fatalf("function text after restore = %s", got)
	}

	// A Date keeps its time value and stays a Date: its methods and setters
	// work on the restored payload.
	val, err = s2.EvalRawContext(context.Background(), `
		const w = __env.when, before = w.toISOString();
		w.setUTCFullYear(2000);
		return [before, w instanceof Date, w.getTime()].join();
	`)
	if err != nil {
		t.Fatalf("post-restore date eval failed: %v", err)
	}
	if got := s2.Format(val); got != `"2021-12-31T23:59:58.007Z,true,978307198007"` {
		t.Fatalf("date after restore = %s", got)
	}
}

// TestFromAsyncSnapshotRestore checks that Array.fromAsync, whose prelude
// function is cached in the native's data on first call, still runs after a
// snapshot restore.
func TestFromAsyncSnapshotRestore(t *testing.T) {
	// Call Array.fromAsync once so its prelude is compiled and cached.
	s1 := engine.NewSession(io.Discard)
	val, err := s1.EvalRawContext(context.Background(), `return (await Array.fromAsync([1, Promise.resolve(2)])).join();`)
	if err != nil || s1.Format(val) != `"1,2"` && s1.Format(val) != "1,2" {
		t.Fatalf("first call: got %v, err %v", val, err)
	}
	blob, err := s1.SaveSnapshot()
	if err != nil {
		t.Fatalf("SaveSnapshot failed: %v", err)
	}

	// Restore into a fresh session and call it again.
	s2 := engine.NewSession(io.Discard)
	if err := s2.RestoreSnapshot(blob); err != nil {
		t.Fatalf("RestoreSnapshot failed: %v", err)
	}
	val, err = s2.EvalRawContext(context.Background(), `return (await Array.fromAsync([3], (x) => x * 2)).join();`)
	if err != nil {
		t.Fatalf("post-restore eval failed: %v", err)
	}
	if got := s2.Format(val); got != `"6"` && got != "6" {
		t.Fatalf("got %s, want 6", got)
	}
}

// TestSnapshotRestoredFunctionMakesClosures checks that a function restored
// from a snapshot can still create closures over its locals and its this.
// Restore once dropped each prototype's capture list, so the first closure
// made after a restore indexed an empty upvalue table and crashed the host.
func TestSnapshotRestoredFunctionMakesClosures(t *testing.T) {
	// Define functions that make closures, without calling them.
	makeSession := func() *engine.Session {
		s := engine.NewSessionWithConfig(engine.SessionConfig{OmitGlobalThis: true})
		s.SetGlobal("__env", vm.ObjValue(s.VM().NewObject()))
		return s
	}
	s1 := makeSession()
	if _, err := s1.EvalRawContext(context.Background(), `
		__env.g = function (n) { let x = n * 2; const f = () => x + 1; x += 3; return [f(), [1, 2].map(v => v + x).join(":")].join(); };
		__env.o = { k: 4, m() { return [1].map(v => this.k + v)[0]; } };
	`); err != nil {
		t.Fatal(err)
	}
	blob, err := s1.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}

	// Call them only after the restore.
	s2 := makeSession()
	if err := s2.RestoreSnapshot(blob); err != nil {
		t.Fatal(err)
	}
	val, err := s2.EvalRawContext(context.Background(), `return __env.g(5) + "|" + __env.o.m();`)
	if err != nil {
		t.Fatal(err)
	}
	if got := s2.Format(val); got != `"14,14:15|5"` {
		t.Fatalf("got %s", got)
	}
}
