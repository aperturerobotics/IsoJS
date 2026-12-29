package engine_test

import (
	"context"
	"testing"
	"time"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// evalText runs src in s and returns its formatted result.
func evalText(t *testing.T, s *engine.Session, src string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	val, err := s.ExecuteProgram(ctx, src)
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	return s.Format(val)
}

// newEnvSession returns a session with an empty object in the global __env.
func newEnvSession(cfg engine.SessionConfig) *engine.Session {
	s := engine.NewSessionWithConfig(cfg)
	s.SetGlobal("__env", vm.ObjValue(s.VM().NewObject()))
	return s
}

// TestRestoreKeepsValues checks that a restored session reads the same values
// as the one that was saved.
func TestRestoreKeepsValues(t *testing.T) {
	for _, tc := range []struct{ name, set, read, want string }{
		{"negative zero", `__env.v = -0`, `String(Object.is(__env.v, -0))`, `"true"`},
		{"smallest int64", `__env.v = -(2n ** 63n)`, `String(__env.v)`, `"-9223372036854775808"`},
		{
			"wide BigInt keys", `__env.v = new Map([[2n ** 80n, "a"], [2n ** 90n, "b"]]); __env.s = new Set([2n ** 100n])`,
			`[__env.v.get(2n ** 80n), __env.v.get(2n ** 90n), __env.v.size, __env.s.has(2n ** 100n)].join()`, `"a,b,2,true"`,
		},
		{
			"symbols", `__env.k = Symbol("size"); __env.f = Symbol.for("shared"); __env.v = { [__env.k]: 1, size: 2 }`,
			`[__env.v[__env.k], __env.v.size, Object.keys(__env.v).join("/"), typeof __env.k, __env.k.description,
				Symbol.for("shared") === __env.f, Symbol.keyFor(__env.f), Symbol("size") === __env.k].join()`,
			`"1,2,size,symbol,size,true,shared,false"`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s1 := newEnvSession(engine.SessionConfig{DefineGlobalThis: true})
			evalText(t, s1, tc.set)
			blob, err := s1.SaveSnapshot()
			if err != nil {
				t.Fatal(err)
			}
			s2 := newEnvSession(engine.SessionConfig{DefineGlobalThis: true})
			if err := s2.RestoreSnapshot(blob); err != nil {
				t.Fatal(err)
			}

			// The saved session shows that the read itself is right.
			for which, s := range map[string]*engine.Session{"saved": s1, "restored": s2} {
				if got := evalText(t, s, tc.read); got != tc.want {
					t.Errorf("%s session reads %s, want %s", which, got, tc.want)
				}
			}
		})
	}
}

// TestRestoreForgetsModules checks that a session loads its modules again after
// a restore, which replaced the heap that held their exports.
func TestRestoreForgetsModules(t *testing.T) {
	// load reads a value from an ES module and one from a required module.
	s := newEnvSession(engine.SessionConfig{ModuleResolver: mapResolver(map[string]string{"/a.js": `export const n = 7`})})
	load := func(when string) {
		ns, err := s.ImportModule(context.Background(), "/a.js")
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		n, err := s.VM().Get(ns.Obj(), s.VM().Atoms.Intern("n"))
		if err != nil || n.Kind != vm.KindNum || n.Num != 7 {
			t.Errorf("%s: the module's n is %+v, %v, want 7", when, n, err)
		}
		if got := evalText(t, s, `String(require("url").URL === URL)`); got != `"true"` {
			t.Errorf("%s: the required URL is the global one: %s, want true", when, got)
		}
	}

	// Load the modules, restore a snapshot from before that, and fill the slots
	// the exports held.
	blob, err := s.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	load("before the restore")
	if err := s.RestoreSnapshot(blob); err != nil {
		t.Fatal(err)
	}
	evalText(t, s, `__env.fill = Array.from({ length: 500 }, (_, i) => ({ i })); 0`)
	load("after the restore")
}

// TestRestoreDropsOldHostCall checks that a host call which ends after a
// restore does not settle a promise of the restored program.
func TestRestoreDropsOldHostCall(t *testing.T) {
	// Give the session a host call that ends when its channel closes.
	s := newEnvSession(engine.SessionConfig{})
	first, second := make(chan struct{}), make(chan struct{})
	calls := []chan struct{}{first, second}
	s.SetGlobal("wait", s.NewAsyncRawFunc("wait", func(_ context.Context, _ *vm.Vm, _ vm.Value, args []vm.Value) func() func(*vm.Vm) (vm.Value, vm.Value, bool) {
		n := vm.Arg(args, 0)
		return func() func(*vm.Vm) (vm.Value, vm.Value, bool) {
			<-calls[int(n.Num)]
			return func(*vm.Vm) (vm.Value, vm.Value, bool) { return n, vm.UndefValue(), false }
		}
	}))
	blob, err := s.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}

	// Start a call, restore, and start another from the same heap state, so its
	// promise takes the same slot.
	evalText(t, s, `wait(0); 0`)
	if err := s.RestoreSnapshot(blob); err != nil {
		t.Fatal(err)
	}
	close(first)
	time.AfterFunc(100*time.Millisecond, func() { close(second) })
	if got := evalText(t, s, `wait(1)`); got != "1" {
		t.Errorf("the second call gave %s, want its own result 1", got)
	}
}

// TestRestoreKeepsResolvers checks that a promise's saved resolve and reject
// functions still settle it as they should, also when the session holds other
// functions in their slots, and that only the first call has an effect.
func TestRestoreKeepsResolvers(t *testing.T) {
	// Save a pending promise whose functions are kept, and one already settled.
	s1 := newEnvSession(engine.SessionConfig{})
	evalText(t, s1, `const make = k => __env[k] = new Promise((res, rej) => { __env[k + "Res"] = res; __env[k + "Rej"] = rej });
		make("a"); make("b"); make("c"); __env.cRes("early"); 0`)
	blob, err := s1.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}

	// Restore into a new session, and into one whose heap has shifted.
	fresh, used := newEnvSession(engine.SessionConfig{}), newEnvSession(engine.SessionConfig{})
	evalText(t, used, `const f = () => 1; for (let i = 0; i < 5; i++) __env[i] = new Promise((res, rej) => { __env["r" + i] = [res, rej] }); 0`)
	for which, s := range map[string]*engine.Session{"fresh": fresh, "used": used} {
		if err := s.RestoreSnapshot(blob); err != nil {
			t.Fatal(err)
		}
		got := evalText(t, s, `__env.aRej("no"); __env.aRes("late"); __env.bRes("yes"); __env.cRej("late");
			Promise.allSettled([__env.a, __env.b, __env.c]).then(rs => rs.map(r => r.status + ":" + (r.reason ?? r.value)).join())`)
		if want := `"rejected:no,fulfilled:yes,fulfilled:early"`; got != want {
			t.Errorf("%s session settles %s, want %s", which, got, want)
		}
	}
}

// TestRestoreLostFunction checks that calling a function the restoring session
// has no code for throws an error the program can catch.
func TestRestoreLostFunction(t *testing.T) {
	s1 := newEnvSession(engine.SessionConfig{})
	s1.SetGlobal("lost", s1.RegisterNative("lostHostFunction", func(*vm.Vm, vm.Value, []vm.Value) vm.Res { return vm.Ok(vm.UndefValue()) }))
	blob, err := s1.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	s2 := newEnvSession(engine.SessionConfig{})
	if err := s2.RestoreSnapshot(blob); err != nil {
		t.Fatal(err)
	}
	if got, want := evalText(t, s2, `let r = "ran"; try { lost() } catch (e) { r = e.name } r`), `"Error"`; got != want {
		t.Errorf("the lost function gives %s, want %s", got, want)
	}
}

// saveAndRestore runs setup in a session, snapshots it, restores into a fresh
// session, and returns both sessions so tests can compare saved and restored.
func saveAndRestore(t *testing.T, cfg engine.SessionConfig, setup string) (*engine.Session, *engine.Session) {
	t.Helper()
	s1 := newEnvSession(cfg)
	evalText(t, s1, setup)
	blob, err := s1.SaveSnapshot()
	if err != nil {
		t.Fatalf("SaveSnapshot: %v", err)
	}
	s2 := newEnvSession(cfg)
	if err := s2.RestoreSnapshot(blob); err != nil {
		t.Fatalf("RestoreSnapshot: %v", err)
	}
	return s1, s2
}

// TestRestoreKeepsGenerators checks that unstarted, suspended, closure-capturing,
// try/finally, yield*-delegating, and completed generators survive snapshot/restore.
func TestRestoreKeepsGenerators(t *testing.T) {
	// Build generators paused at different lifecycle points, including one whose
	// captured local lives in a closure cell on the saved stack.
	const setup = `
		function* counter(start) {
			let n = start;
			const bump = () => ++n;
			const step = yield bump;
			n += step ?? 0;
			try {
				yield n;
			} finally {
				__env.finallyRan = ( (__env.finallyRan ?? 0) + 1 );
			}
			return n * 10;
		}
		function* inner() { yield "a"; yield "b"; return "done-inner"; }
		function* outer() { const r = yield* inner(); yield r; }

		__env.unstarted = counter(10);
		__env.mid = counter(100);
		__env.bump = __env.mid.next().value;
		__env.bump();
		__env.inTry = counter(5);
		__env.inTry.next();
		__env.inTry.next(2);
		__env.del = outer();
		__env.delFirst = __env.del.next().value;
		__env.done = counter(1);
		__env.done.return("early");
		0
	`
	s1, s2 := saveAndRestore(t, engine.SessionConfig{DefineGlobalThis: true}, setup)

	// Advance every generator in both sessions and verify identical outputs.
	const read = `
		const u1 = __env.unstarted.next().value();
		const u2 = __env.unstarted.next(4).value;
		const m1 = __env.mid.next(5).value;
		const m2 = __env.mid.next().value;
		const tRet = __env.inTry.return("stop");
		const d2 = __env.del.next().value;
		const d3 = __env.del.next().value;
		const d4 = __env.del.next().done;
		const doneAgain = __env.done.next();
		[u1, u2, m1, m2, tRet.value, tRet.done, __env.finallyRan, __env.delFirst, d2, d3, d4, doneAgain.done].join(",")
	`
	want := `"11,15,106,1060,stop,true,2,a,b,done-inner,true,true"`
	for which, s := range map[string]*engine.Session{"saved": s1, "restored": s2} {
		if got := evalText(t, s, read); got != want {
			t.Errorf("%s session reads %s, want %s", which, got, want)
		}
	}
}

// TestRestoreKeepsAsyncGenerators checks that async generators paused at yield
// or suspended at await survive snapshot/restore and settle when resumed.
func TestRestoreKeepsAsyncGenerators(t *testing.T) {
	// Pause one async generator at yield and a second one at await on a pending promise.
	const setup = `
		(async () => {
			async function* agen(gate) {
				const a = yield 10;
				const b = await gate;
				yield a + b;
			}
			__env.gate1 = new Promise((res) => { __env.openGate1 = res; });
			__env.ag1 = agen(__env.gate1);
			__env.first1 = (await __env.ag1.next()).value;

			__env.gate2 = new Promise((res) => { __env.openGate2 = res; });
			__env.ag2 = agen(__env.gate2);
			__env.first2 = (await __env.ag2.next()).value;
			__env.pending2 = __env.ag2.next(5);
			return 0;
		})()
	`
	s1, s2 := saveAndRestore(t, engine.SessionConfig{DefineGlobalThis: true}, setup)

	// Resume both async generators and settle their awaited promises after restore.
	const read = `
		(async () => {
			const p1 = __env.ag1.next(7);
			__env.openGate1(35);
			__env.openGate2(95);
			const r1 = await p1;
			const r1End = await __env.ag1.next();
			const r2 = await __env.pending2;
			const r2End = await __env.ag2.next();
			return [__env.first1, r1.value, r1End.done, __env.first2, r2.value, r2End.done].join(",");
		})()
	`
	want := `"10,42,true,10,100,true"`
	for which, s := range map[string]*engine.Session{"saved": s1, "restored": s2} {
		if got := evalText(t, s, read); got != want {
			t.Errorf("%s session reads %s, want %s", which, got, want)
		}
	}
}

// TestRestoreKeepsIterators checks that Map, Set, Array, TypedArray, String,
// and Iterator Helper iterators keep their exact cursor positions across
// snapshot/restore, including deleted Map entries and exhausted iterators.
func TestRestoreKeepsIterators(t *testing.T) {
	// Advance each iterator halfway before taking the snapshot.
	const setup = `
		__env.m = new Map([["a", 1], ["b", 2], ["c", 3], ["d", 4]]);
		__env.m.delete("a");
		__env.mit = __env.m.entries();
		__env.mFirst = __env.mit.next().value.join(":");

		__env.mEnd = new Map([["only", 9]]);
		__env.mitEnd = __env.mEnd.keys();
		__env.mitEnd.next();

		__env.mDone = new Map([["x", 1]]);
		__env.mitDone = __env.mDone.keys();
		__env.mitDone.next();
		__env.mitDone.next();

		__env.set = new Set([10, 20, 30, 40]);
		__env.set.delete(10);
		__env.sit = __env.set.values();
		__env.sFirst = __env.sit.next().value;

		__env.arr = [100, 200, 300];
		__env.ait = __env.arr.entries();
		__env.aFirst = __env.ait.next().value.join(":");

		__env.u8 = new Uint8Array([5, 6, 7]);
		__env.uit = __env.u8.values();
		__env.uFirst = __env.uit.next().value;

		__env.strIt = "αβγ"[Symbol.iterator]();
		__env.strFirst = __env.strIt.next().value;

		__env.helper = [1, 2, 3, 4, 5].values().filter((x) => x % 2 === 1).map((x) => x * 10);
		__env.hFirst = __env.helper.next().value;
		0
	`
	s1, s2 := saveAndRestore(t, engine.SessionConfig{DefineGlobalThis: true}, setup)

	// Continue stepping every iterator and verify live additions and exhaustion.
	const read = `
		__env.mEnd.set("after", 10);
		__env.mDone.set("never", 2);
		const mRest = [...__env.mit].map(([k, v]) => k + ":" + v).join("/");
		const mEndNext = __env.mitEnd.next().value;
		const mDoneNext = __env.mitDone.next().done;
		const sRest = [...__env.sit].join("/");
		const aRest = [...__env.ait].map(([k, v]) => k + ":" + v).join("/");
		const uRest = [...__env.uit].join("/");
		const strRest = [...__env.strIt].join("");
		const hRest = [...__env.helper].join("/");
		[__env.mFirst, mRest, mEndNext, mDoneNext, __env.sFirst, sRest, __env.aFirst, aRest, __env.uFirst, uRest, __env.strFirst, strRest, __env.hFirst, hRest].join("|")
	`
	want := `"b:2|c:3/d:4|after|true|20|30/40|0:100|1:200/2:300|5|6/7|α|βγ|10|30/50"`
	for which, s := range map[string]*engine.Session{"saved": s1, "restored": s2} {
		if got := evalText(t, s, read); got != want {
			t.Errorf("%s session reads %s, want %s", which, got, want)
		}
	}
}

// TestRestoreKeepsPromiseReactions checks that pending .then, .catch, .finally
// chains and suspended async/await coroutines survive snapshot/restore and fire
// when their promises settle after restore.
func TestRestoreKeepsPromiseReactions(t *testing.T) {
	// Attach .then, .catch, .finally, and an async/await continuation before saving.
	const setup = `
		__env.log = [];
		__env.pFul = new Promise((res) => { __env.resFul = res; });
		__env.chainFul = __env.pFul
			.then((v) => { __env.log.push("then1:" + v); return v + 1; })
			.finally(() => { __env.log.push("finFul"); })
			.then((v) => { __env.log.push("then2:" + v); return v * 2; });

		__env.pRej = new Promise((_, rej) => { __env.rejRej = rej; });
		__env.chainRej = __env.pRej
			.then(() => "skip")
			.catch((e) => { __env.log.push("catch:" + e); return "recovered:" + e; })
			.finally(() => { __env.log.push("finRej"); });

		__env.pAwait = new Promise((res) => { __env.resAwait = res; });
		__env.awaited = (async () => {
			const prefix = "res=";
			const v = await __env.pAwait;
			return prefix + (v + 100);
		})();
		0
	`
	s1, s2 := saveAndRestore(t, engine.SessionConfig{DefineGlobalThis: true}, setup)

	// Settle all three promises after restore and await the derived chains.
	const read = `
		(async () => {
			__env.resFul(20);
			__env.rejRej("boom");
			__env.resAwait(23);
			const [a, b, c] = await Promise.all([__env.chainFul, __env.chainRej, __env.awaited]);
			return [a, b, c, __env.log.join(";")].join("|");
		})()
	`
	want := `"42|recovered:boom|res=123|then1:20;finFul;catch:boom;finRej;then2:21"`
	for which, s := range map[string]*engine.Session{"saved": s1, "restored": s2} {
		if got := evalText(t, s, read); got != want {
			t.Errorf("%s session reads %s, want %s", which, got, want)
		}
	}
}

// TestRestoreKeepsWebObjects checks that URL, linked and standalone
// URLSearchParams, Headers, and their live iterators survive snapshot/restore.
func TestRestoreKeepsWebObjects(t *testing.T) {
	// Construct URL, URLSearchParams, Headers, and mid-stream iterators.
	const setup = `
		__env.url = new URL("https://user:pass@example.com:8443/a/b?k=1&k=2#frag");
		__env.linked = __env.url.searchParams;
		__env.opaque = new URL("mailto:alice@example.com");
		__env.params = new URLSearchParams("x=1&y=2&x=3");
		__env.pIt = __env.params.entries();
		__env.pFirst = __env.pIt.next().value.join("=");

		__env.headers = new Headers([["X-Test", "one"], ["Content-Type", "text/plain"]]);
		__env.headers.append("Set-Cookie", "a=1");
		__env.headers.append("Set-Cookie", "b=2");
		__env.hIt = __env.headers.entries();
		__env.hFirst = __env.hIt.next().value.join("=");
		0
	`
	s1, s2 := saveAndRestore(t, engine.SessionConfig{DefineGlobalThis: true}, setup)

	// Verify getters, bidirectional URL/searchParams sync, Headers, and iterators.
	const read = `
		__env.linked.append("z", "9");
		const afterAppend = __env.url.href;
		__env.url.search = "?solo=yes";
		const afterSearch = __env.linked.get("solo");
		const pRest = [...__env.pIt].map(([k, v]) => k + "=" + v).join("&");
		const cookies = __env.headers.getSetCookie().join(";");
		const hRest = [...__env.hIt].map(([k, v]) => k + "=" + v).join(",");
		[
			__env.url.searchParams === __env.linked,
			afterAppend,
			afterSearch,
			__env.opaque.href,
			__env.pFirst,
			pRest,
			__env.headers.get("x-test"),
			cookies,
			__env.hFirst,
			hRest,
		].join("|")
	`
	want := `"true|https://user:pass@example.com:8443/a/b?k=1&k=2&z=9#frag|yes|mailto:alice@example.com|x=1|y=2&x=3|one|a=1;b=2|content-type=text/plain|x-test=one,set-cookie=a=1,set-cookie=b=2"`
	for which, s := range map[string]*engine.Session{"saved": s1, "restored": s2} {
		if got := evalText(t, s, read); got != want {
			t.Errorf("%s session reads %s, want %s", which, got, want)
		}
	}
}

// TestRestoreKeepsTextDecoder checks that TextDecoder options and buffered
// streaming bytes survive snapshot/restore.
func TestRestoreKeepsTextDecoder(t *testing.T) {
	// Feed the first two bytes of the 4-byte UTF-8 sequence for U+1F600 (😀).
	const setup = `
		__env.dec = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true });
		__env.part1 = __env.dec.decode(new Uint8Array([0xF0, 0x9F]), { stream: true });
		0
	`
	s1, s2 := saveAndRestore(t, engine.SessionConfig{DefineGlobalThis: true}, setup)

	// Feed the remaining two bytes after restore and check fatal option survived.
	const read = `
		const part2 = __env.dec.decode(new Uint8Array([0x98, 0x80]));
		let threw = false;
		try { __env.dec.decode(new Uint8Array([0xFF])); } catch (e) { threw = e.name === "TypeError"; }
		[__env.part1, part2, __env.dec.fatal, __env.dec.ignoreBOM, threw].join(",")
	`
	want := `",😀,true,true,true"`
	for which, s := range map[string]*engine.Session{"saved": s1, "restored": s2} {
		if got := evalText(t, s, read); got != want {
			t.Errorf("%s session reads %s, want %s", which, got, want)
		}
	}
}

// TestRestoreWeakMapPrunesDeadEntries checks that SaveSnapshot omits unreachable
// WeakMap entries cleanly even before collection runs, without leaving dangling
// string references.
func TestRestoreWeakMapPrunesDeadEntries(t *testing.T) {
	const setup = `
		__env.liveKey = { id: 1 };
		__env.wm = new WeakMap();
		__env.wm.set(__env.liveKey, "kept-" + String(42));
		__env.wm.set({ dead: true }, "gone-" + "x".repeat(100));
		0
	`
	s1, s2 := saveAndRestore(t, engine.SessionConfig{DefineGlobalThis: true}, setup)
	for which, s := range map[string]*engine.Session{"saved": s1, "restored": s2} {
		if got := evalText(t, s, `__env.wm.get(__env.liveKey)`); got != `"kept-42"` {
			t.Errorf("%s session reads %s, want \"kept-42\"", which, got)
		}
	}
}

// TestRestoreDeletedBuiltinWithDynamicString checks that mutating a built-in
// object with a freshly allocated string and deleting all references to that
// built-in before SaveSnapshot still produces a valid, restorable snapshot.
func TestRestoreDeletedBuiltinWithDynamicString(t *testing.T) {
	const setup = `
		URL.tag = "dyn-" + "x".repeat(32);
		delete globalThis.URL;
		__env.ok = typeof globalThis.URL;
		0
	`
	s1, s2 := saveAndRestore(t, engine.SessionConfig{DefineGlobalThis: true}, setup)
	for which, s := range map[string]*engine.Session{"saved": s1, "restored": s2} {
		if got := evalText(t, s, `[__env.ok, typeof globalThis.URL].join(",")`); got != `"undefined,undefined"` {
			t.Errorf("%s session reads %s, want \"undefined,undefined\"", which, got)
		}
	}
}

// TestRestoreAsyncAwaitInsideTryBlock checks that an async function suspended
// at await while called inside a try block restores and resumes cleanly.
func TestRestoreAsyncAwaitInsideTryBlock(t *testing.T) {
	const setup = `
		__env.p = new Promise((res) => { __env.res = res; });
		async function run() {
			try {
				const v = await __env.p;
				return v + 1;
			} catch (e) {
				return "caught:" + e;
			}
		}
		try {
			__env.out = run();
		} catch (e) {}
		0
	`
	s1, s2 := saveAndRestore(t, engine.SessionConfig{DefineGlobalThis: true}, setup)
	for which, s := range map[string]*engine.Session{"saved": s1, "restored": s2} {
		if got := evalText(t, s, `__env.res(41); __env.out`); got != "42" {
			t.Errorf("%s session reads %s, want 42", which, got)
		}
	}
}
