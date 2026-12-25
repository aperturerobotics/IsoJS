package engine_test

import (
	"context"
	"testing"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// TestSnapshotSharesText checks that a snapshot grows with the text a session
// holds rather than with the square of it. Building one string a piece at a
// time leaves a string per step; a snapshot that wrote each out whole turned
// a few megabytes of agent output into gigabytes. Every case ends with a
// 256 KiB string whose steps add up to 512 MiB.
func TestSnapshotSharesText(t *testing.T) {
	const piece = `const p = "abcdefgh".repeat(8); `
	for name, src := range map[string]string{
		"append":        piece + `let s = ""; for (let i = 0; i < 4096; i++) s += p; __env.s = s;`,
		"prepend":       piece + `let s = ""; for (let i = 0; i < 4096; i++) s = p + s; __env.s = s;`,
		"append read":   piece + `let s = "", n = 0; for (let i = 0; i < 4096; i++) { s += p; n += s.charCodeAt(i) } __env.s = s;`,
		"rope read":     piece + `let s = "", n = 0; for (let i = 0; i < 4096; i++) { s += p.slice(0, 32) + p.slice(32); n += s.charCodeAt(0) } __env.s = s;`,
		"prepend read":  piece + `let s = "", n = 0; for (let i = 0; i < 4096; i++) { s = p + s; n += s.charCodeAt(0) } __env.s = s;`,
		"two strings":   piece + `let s = "", b = "", n = 0; for (let i = 0; i < 4096; i++) { s += p; n += s.charCodeAt(0); b += p; n += b.charCodeAt(0) } __env.s = s;`,
		"kept prefixes": piece + `let s = ""; __env.all = []; for (let i = 0; i < 4096; i++) { s += p; s.charCodeAt(i); __env.all.push(s) } __env.s = s;`,
	} {
		t.Run(name, func(t *testing.T) {
			// Build the string, and save it with the session.
			makeSession := func() *engine.Session {
				s := engine.NewSessionWithConfig(engine.SessionConfig{Limits: vm.Limits{Collect: true}})
				s.SetGlobal("__env", vm.ObjValue(s.VM().NewObject()))
				return s
			}
			s1 := makeSession()
			if _, err := s1.EvalRawContext(context.Background(), src); err != nil {
				t.Fatal(err)
			}
			blob, err := s1.SaveSnapshot()
			if err != nil {
				t.Fatal(err)
			}
			if limit := 4 << 20; len(blob) > limit {
				t.Errorf("snapshot of a 256 KiB string is %d bytes, want at most %d", len(blob), limit)
			}

			// The restored session, and the saved one, read the same text and
			// go on extending it.
			s2 := makeSession()
			if err := s2.RestoreSnapshot(blob); err != nil {
				t.Fatal(err)
			}
			const read = `const w = "abcdefgh".repeat(8 * 4096); __env.s += "z";
				[__env.s === w + "z", __env.s.length, (__env.all ?? [w.slice(0, 64)])[0].length].join()`
			for which, s := range map[string]*engine.Session{"saved": s1, "restored": s2} {
				val, err := s.EvalRawContext(context.Background(), read)
				if err != nil {
					t.Fatalf("%s: %v", which, err)
				}
				if got, want := s.Format(val), `"true,262145,64"`; got != want {
					t.Errorf("%s session reads %s, want %s", which, got, want)
				}
			}
		})
	}
}

// TestSnapshotKeepsReachableText checks that a snapshot, which leaves out the
// text of strings the program cannot reach, keeps the text of one held in any
// kind of place. The program makes every string as it runs, so no constant
// keeps one alive.
func TestSnapshotKeepsReachableText(t *testing.T) {
	// Hold one flat string and one rope in each kind of holder.
	const hold = `
		const flat = (n) => ("f" + n + "-").repeat(12);
		const rope = (n) => flat(n) + flat(n + 1);
		const holders = {};
		const add = (name, make) => { holders[name + " flat"] = make(flat(name)); holders[name + " rope"] = make(rope(name)); };
		add("property", (s) => { const o = { s }; return () => o.s; });
		add("array", (s) => { const a = [0, s]; return () => a[1]; });
		add("closure", (s) => () => s);
		add("cell", (s) => { let c = ""; const set = (x) => { c = x }; set(s); return () => c; });
		add("map key", (s) => { const m = new Map([[s, 1]]); return () => [...m.keys()][0]; });
		add("map value", (s) => { const m = new Map([[1, s]]); return () => m.get(1); });
		add("set", (s) => { const m = new Set([s]); return () => [...m][0]; });
		add("weak map", (s) => { const k = {}; const m = new WeakMap([[k, s]]); return () => m.get(k); });
		add("getter", (s) => { const o = { get s() { return s } }; return () => o.s; });
		add("bound", (s) => { const f = function (x) { return this.t + x }.bind({ t: "" }, s); return () => f(); });
		add("class field", (s) => { class C { s = s; read() { return this.s } } const c = new C(); return () => c.read(); });
		add("error", (s) => { const e = new Error(s); return () => e.message; });
		add("prototype", (s) => { const o = Object.create({ s }); return () => o.s; });
		add("key", (s) => { const o = { [s]: 1 }; return () => Object.keys(o)[0]; });
		__env.holders = holders;`
	const read = `
		const flat = (n) => ("f" + n + "-").repeat(12);
		Object.entries(__env.holders).filter(([name, get]) => {
			const n = name.slice(0, -5);
			return get() !== (name.endsWith("rope") ? flat(n) + flat(n + 1) : flat(n));
		}).map(([name]) => name).concat(Object.keys(__env.holders).length).join()`

	// Read every holder back in the saved session and in a restored one.
	makeSession := func() *engine.Session {
		s := engine.NewSessionWithConfig(engine.SessionConfig{Limits: vm.Limits{Collect: true}})
		s.SetGlobal("__env", vm.ObjValue(s.VM().NewObject()))
		return s
	}
	s1, s2 := makeSession(), makeSession()
	if _, err := s1.EvalRawContext(context.Background(), hold); err != nil {
		t.Fatal(err)
	}
	blob, err := s1.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	if err := s2.RestoreSnapshot(blob); err != nil {
		t.Fatal(err)
	}
	for which, s := range map[string]*engine.Session{"saved": s1, "restored": s2} {
		val, err := s.EvalRawContext(context.Background(), read)
		if err != nil {
			t.Fatalf("%s: %v", which, err)
		}
		if got := s.Format(val); got != `"28"` {
			t.Errorf("%s session lost text: %s, want \"28\"", which, got)
		}
	}
}

// TestSnapshotAfterRestoreIntoUsedSession checks that a session restored to a
// smaller heap can be saved again. The run before the restore leaves the ids
// of its coroutine and of its globals past the end of the restored heap.
func TestSnapshotAfterRestoreIntoUsedSession(t *testing.T) {
	// Save a new session, then use it and restore it.
	s := engine.NewSessionWithConfig(engine.SessionConfig{Limits: vm.Limits{Collect: true}})
	blob, err := s.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	const use = `const kept = []; for (let i = 0; i < 5000; i++) kept.push({ i });
		(async () => { const held = { a: 1 }; await new Promise(() => {}); return held })(); 1`
	if _, err := s.EvalRawContext(context.Background(), use); err != nil {
		t.Fatal(err)
	}
	if err := s.RestoreSnapshot(blob); err != nil {
		t.Fatal(err)
	}

	// It saves, runs, and saves again.
	for range 2 {
		if _, err := s.SaveSnapshot(); err != nil {
			t.Fatal(err)
		}
		val, err := s.EvalRawContext(context.Background(), `"ab".repeat(3)`)
		if err != nil || s.Format(val) != `"ababab"` {
			t.Fatalf("restored session returned %v, %v", val, err)
		}
	}
}

// TestSnapshotKeepsRopeLength checks that reading the length of a restored
// rope does not flatten it: under a heap limit the text would not fit, and the
// saved session reads the length without it.
func TestSnapshotKeepsRopeLength(t *testing.T) {
	// Double a string to 8 MiB under an 8 MiB limit.
	makeSession := func() *engine.Session {
		s := engine.NewSessionWithConfig(engine.SessionConfig{Limits: vm.Limits{Collect: true, MaxHeapBytes: new(uint64(8 << 20))}})
		s.SetGlobal("__env", vm.ObjValue(s.VM().NewObject()))
		return s
	}
	s1, s2 := makeSession(), makeSession()
	const double = `let s = "x".repeat(64); for (let i = 0; i < 17; i++) s += s; __env.s = s; 1`
	if _, err := s1.EvalRawContext(context.Background(), double); err != nil {
		t.Fatal(err)
	}
	blob, err := s1.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	if err := s2.RestoreSnapshot(blob); err != nil {
		t.Fatal(err)
	}
	for which, s := range map[string]*engine.Session{"saved": s1, "restored": s2} {
		val, err := s.EvalRawContext(context.Background(), `__env.s.length`)
		if err != nil || s.Format(val) != "8388608" {
			t.Errorf("%s session reads length %v, %v", which, val, err)
		}
	}
}
