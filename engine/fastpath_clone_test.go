package engine_test

import (
	"fmt"
	"io"
	"sync"
	"testing"

	"github.com/aperturerobotics/isojs/compiler"
	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// TestCloneCOWAndSnapshotIsolation checks that copy-on-write built-in
// properties and shared string tables isolate mutations across sessions and
// preserve snapshot save/restore compatibility.
func TestCloneCOWAndSnapshotIsolation(t *testing.T) {
	// Mutate built-in prototypes and globals in session 1.
	s1 := engine.NewSessionWithConfig(engine.SessionConfig{Stdout: io.Discard, DefineGlobalThis: true})
	val, err := s1.Eval(`
		Object.prototype.tag = "mutated";
		Array.prototype.extra = 99;
		globalThis.sharedCheck = { a: 1, b: 2 };
		delete Object.prototype.tag;
		Object.prototype.kept = 42;
		return [({}).kept, ([]).extra, sharedCheck.a + sharedCheck.b].join(",");
	`)
	if err != nil {
		t.Fatalf("session 1 eval failed: %v", err)
	}
	if got := s1.VM().Atoms.Get(val.Str()); got != "42,99,3" {
		t.Fatalf("session 1 got %q, want 42,99,3", got)
	}

	// Confirm session 2 sees untouched built-ins and string table.
	s2 := engine.NewSessionWithConfig(engine.SessionConfig{Stdout: io.Discard, DefineGlobalThis: true})
	val2, err := s2.Eval(`
		return [typeof ({}).kept, typeof ([]).extra, typeof globalThis.sharedCheck].join(",");
	`)
	if err != nil {
		t.Fatalf("session 2 eval failed: %v", err)
	}
	if got := s2.VM().Atoms.Get(val2.Str()); got != "undefined,undefined,undefined" {
		t.Fatalf("session 2 saw leaked template mutation: %q", got)
	}

	// Round-trip session 1 through snapshot save and restore.
	snap, err := s1.SaveSnapshot()
	if err != nil {
		t.Fatalf("SaveSnapshot failed: %v", err)
	}
	s3 := engine.NewSessionWithConfig(engine.SessionConfig{Stdout: io.Discard, DefineGlobalThis: true})
	if err := s3.RestoreSnapshot(snap); err != nil {
		t.Fatalf("RestoreSnapshot failed: %v", err)
	}
	val3, err := s3.Eval(`return [({}).kept, ([]).extra, sharedCheck.a + sharedCheck.b].join(",");`)
	if err != nil {
		t.Fatalf("restored session eval failed: %v", err)
	}
	if got := s3.VM().Atoms.Get(val3.Str()); got != "42,99,3" {
		t.Fatalf("restored session got %q, want 42,99,3", got)
	}
}

// TestNativeGetterAndHotPathSemantics verifies native getter FastFns,
// Promise.resolve thenables, array callback dense/hole behavior, iterator
// helper chains, Proxy get traps, and JSON heterogeneous roundtrips.
func TestNativeGetterAndHotPathSemantics(t *testing.T) {
	// Exercise native getter IC hits, callbacks, iterators, proxies, and JSON.
	s := engine.NewSessionWithConfig(engine.SessionConfig{
		Stdout:           io.Discard,
		DefineGlobalThis: true,
		Limits:           vm.Limits{AllowCircular: true},
	})
	val, err := s.Eval(`
		const u8 = new Uint8Array([10, 20, 30, 40]);
		const sub = u8.subarray(1, 3);
		const dv = new DataView(sub.buffer, sub.byteOffset, sub.byteLength);
		const m = new Map([["a", 1], ["b", 2]]);
		const st = new Set([1, 2, 3]);
		let bad = 0;
		const blGet = (Object.getOwnPropertyDescriptor(Uint8Array.prototype, "byteLength") || Object.getOwnPropertyDescriptor(Object.getPrototypeOf(Uint8Array.prototype), "byteLength") || Object.getOwnPropertyDescriptor(ArrayBuffer.prototype, "byteLength")).get;
		const szGet = Object.getOwnPropertyDescriptor(Map.prototype, "size").get;
		try { blGet.call({}); } catch (e) { if (e instanceof TypeError) bad++; }
		try { szGet.call(st); } catch (e) { if (e instanceof TypeError) bad++; }

		const sparse = [1, , 3, 4];
		const mapped = sparse.map((x) => x * 2);
		const filtered = sparse.filter((x) => x > 1);
		const reduced = sparse.reduce((a, b) => a + b, 0);

		const iterRes = [1, 2, 3, 4, 5, 6].values().map((x) => x * 2).filter((x) => x % 4 === 0).reduce((a, b) => a + b, 0);

		const p1 = new Proxy({ a: 5 }, { get(t, k, r) { return Reflect.get(t, k, r) + 1; } });
		const p2 = new Proxy({ a: 5 }, { get(t) { return t.a + 2; } });
		const p3 = new Proxy({ a: 5 }, { get: (t, k, r) => Reflect.get(t, k, r) + 3 });

		const tree = { left: { a: 1, b: "x", c: [1, 2], d: null }, right: { a: 2, b: "y", c: [3], d: true }, list: [1, "1"] };
		const rt = JSON.parse(JSON.stringify(tree));
		let cycErr = false;
		const cyc = {};
		cyc.self = cyc;
		try { JSON.stringify(cyc); } catch (e) { cycErr = e instanceof TypeError; }
		const withToJSON = JSON.stringify({ x: { toJSON() { return 77; } } });

		return [
			sub.length, sub.byteLength, sub.byteOffset, sub.buffer.byteLength,
			dv.byteLength, dv.byteOffset, dv.buffer === sub.buffer,
			m.size, st.size, bad,
			1 in mapped, mapped[2], filtered.length, reduced,
			iterRes, p1.a, p2.a, p3.a,
			rt.left.b + rt.right.a, cycErr, withToJSON,
		].join("|");
	`)
	if err != nil {
		t.Fatalf("eval failed: %v", err)
	}
	want := `2|2|1|4|2|1|true|2|3|2|false|6|2|8|24|6|7|8|x2|true|{"x":77}`
	if got := s.VM().Atoms.Get(val.Str()); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// TestPromiseResolveThenable verifies ResolveWith fast path still observes
// both own thenable properties and Object.prototype.then.
func TestPromiseResolveThenable(t *testing.T) {
	// Check plain object, own thenable, and inherited Object.prototype.then.
	s := engine.NewSessionWithConfig(engine.SessionConfig{Stdout: io.Discard, DefineGlobalThis: true})
	val, err := s.Eval(`
		const plain = await Promise.resolve({ v: 10 });
		const ownThen = await Promise.resolve({ then(res) { res(20); } });
		Object.prototype.then = function(res) { res(this.v + 5); };
		const protoThen = await Promise.resolve({ v: 30 });
		delete Object.prototype.then;
		return plain.v + ownThen + protoThen;
	`)
	if err != nil {
		t.Fatalf("promise eval failed: %v", err)
	}
	if val.Num != 65 {
		t.Fatalf("got %v, want 65", val.Num)
	}
}

// TestTemplateMutationAfterCloneICWriteRace checks that mutating multiple
// same-shape pre-existing objects on a template VM after Clone hits the
// copy-on-write guard instead of writing through the execSetProp IC fast path
// into property tables shared with a concurrently running clone.
func TestTemplateMutationAfterCloneICWriteRace(t *testing.T) {
	// Build a template with two pre-existing objects sharing the same shape.
	tpl := vm.New(vm.RunHost{}, vm.Limits{}, vm.NewStrings())
	engine.InstallBuiltins(tpl, io.Discard)
	xAtom := tpl.Atoms.Intern("x")
	o1 := tpl.Alloc(vm.NewObj(tpl.Realm.ObjectProto, vm.ObjOrdinary))
	o2 := tpl.Alloc(vm.NewObj(tpl.Realm.ObjectProto, vm.ObjOrdinary))
	if err := tpl.SetProp(o1, xAtom, vm.NumValue(1)); err != nil {
		t.Fatalf("SetProp o1 failed: %v", err)
	}
	if err := tpl.SetProp(o2, xAtom, vm.NumValue(1)); err != nil {
		t.Fatalf("SetProp o2 failed: %v", err)
	}
	s1, s2 := tpl.Heap.Get(o1).Props.Shape, tpl.Heap.Get(o2).Props.Shape
	if s1 == 0 || s1 != s2 {
		t.Fatalf("expected matching non-zero shared shape, got %d and %d", s1, s2)
	}
	tpl.Global("o1", vm.ObjValue(o1))
	tpl.Global("o2", vm.ObjValue(o2))

	// Clone the template, then load a writer on tpl and a reader on clone.
	clone := tpl.Clone(vm.RunHost{}, vm.Limits{})
	prepare := func(v *vm.Vm, src string) vm.Value {
		t.Helper()
		var atoms compiler.Strings
		prog, cerr := compiler.Compile(src, false, &atoms)
		if cerr != nil {
			t.Fatalf("compile failed: %v", cerr)
		}
		entry, err := engine.AppendProgram(v, prog, &atoms)
		if err != nil {
			t.Fatalf("append program failed: %v", err)
		}
		fnObj := vm.NewObj(v.Realm.FunctionProto, vm.ObjClosure)
		fnObj.SetClosure(&vm.ClosureData{Proto: entry, Home: vm.NoID})
		return vm.ObjValue(v.Alloc(fnObj))
	}
	writerFn := prepare(tpl, `
		const objs = [o1, o2];
		for (let i = 0; i < 400; i++) {
			for (let j = 0; j < objs.length; j++) {
				objs[j].x = i + j + 10;
			}
		}
		return o1.x + o2.x;
	`)
	readerFn := prepare(clone, `
		let sum = 0;
		for (let i = 0; i < 400; i++) {
			if (o1.x !== 1 || o2.x !== 1) {
				throw new Error("leaked: " + o1.x + "," + o2.x);
			}
			sum += o1.x + o2.x;
		}
		return sum;
	`)

	// Run the template writer and clone reader concurrently under -race.
	var (
		wg    sync.WaitGroup
		errCh = make(chan error, 2)
	)
	wg.Add(2)
	runPromise := func(v *vm.Vm, fn vm.Value, label string, want float64) {
		defer wg.Done()
		res := v.Call(fn, vm.UndefValue(), nil)
		if res.IsErr || res.Value.Kind != vm.KindObj {
			errCh <- fmt.Errorf("%s run err=%v val=%+v, want fulfilled %v", label, res.IsErr, res.Value, want)
			return
		}
		pd := v.Heap.Get(res.Value.Obj()).Promise()
		if pd == nil || pd.Status != vm.PromiseFulfilled || pd.Value.Num != want {
			errCh <- fmt.Errorf("%s promise=%+v, want fulfilled %v", label, pd, want)
		}
	}
	go runPromise(tpl, writerFn, "template", 819)
	go runPromise(clone, readerFn, "clone", 800)
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
}
