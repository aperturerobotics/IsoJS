package sessions

import (
	"reflect"
	"slices"
	"testing"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

func TestLiveSessionEnterRootsGCAndHostCtx(t *testing.T) {
	// Exercise Enter, HostCtx object/array/bytes/freeze/direct-fn, Root+GC, and SetData.
	ls, err := StartLiveSession(`
		function greet(name) {
			console.log("hi " + name);
			return { greeting: "hello " + name, list: [10, 20] };
		}
	`, engine.SessionConfig{})
	if err != nil {
		t.Fatalf("StartLiveSession() error = %v", err)
	}
	defer ls.Close()

	var pinned Root
	if err := ls.Enter(func(ctx *HostCtx) {
		// Register a direct host function and call it from JS.
		ctx.DefineDirect("triple", func(_ *HostCtx, args Args) (Val, error) {
			n, _ := args.Get(0).AsFloat64()
			return Num(n * 3), nil
		})
		res, err := ctx.Eval("triple(14)")
		if err != nil {
			t.Fatalf("Eval(triple) error = %v", err)
		}
		if n, ok := res.AsFloat64(); !ok || n != 42 {
			t.Fatalf("triple(14) = %v, %v", n, ok)
		}

		// Invoke greet and inspect the returned object and array through HostCtx.
		fn, err := ctx.GetGlobal("greet")
		if err != nil {
			t.Fatalf("GetGlobal(greet) error = %v", err)
		}
		obj, err := ctx.Call(fn, Undefined(), []Val{ctx.String("iso")})
		if err != nil {
			t.Fatalf("Call(greet) error = %v", err)
		}
		g, err := ctx.Get(obj, "greeting")
		if err != nil {
			t.Fatalf("Get(greeting) error = %v", err)
		}
		if txt, ok := ctx.Text(g); !ok || txt != "hello iso" {
			t.Fatalf("greeting = %q, %v", txt, ok)
		}
		list, err := ctx.Get(obj, "list")
		if err != nil || !ctx.IsArray(list) {
			t.Fatalf("Get(list) = %+v, err=%v", list, err)
		}
		elem, err := ctx.GetIndex(list, 1)
		if err != nil {
			t.Fatalf("GetIndex(1) error = %v", err)
		}
		if n, ok := elem.AsFloat64(); !ok || n != 20 {
			t.Fatalf("list[1] = %v, %v", n, ok)
		}

		// Exercise NewBytes, Bytes, Freeze, and Keys.
		bval := ctx.NewBytes([]byte{1, 2, 3})
		if raw, ok := ctx.Bytes(bval); !ok || !slices.Equal(raw, []byte{1, 2, 3}) {
			t.Fatalf("Bytes() = %v, %v", raw, ok)
		}
		if !ctx.Freeze(obj) || !ctx.IsFrozen(obj) {
			t.Fatal("Freeze/IsFrozen failed")
		}
		if len(ctx.Keys(obj)) != 2 {
			t.Fatalf("len(Keys(obj)) = %d, want 2", len(ctx.Keys(obj)))
		}

		var ok bool
		pinned, ok = ctx.Root(obj)
		if !ok {
			t.Fatal("Root() failed")
		}
	}); err != nil {
		t.Fatalf("Enter() error = %v", err)
	}

	// Run real VM GC and confirm the pinned root survives.
	ls.CollectGarbage()
	if err := ls.Enter(func(ctx *HostCtx) {
		val, ok := ctx.Resolve(pinned)
		if !ok {
			t.Fatal("pinned root lost across CollectGarbage")
		}
		g, err := ctx.Get(val, "greeting")
		if err != nil {
			t.Fatalf("Get(greeting) after GC error = %v", err)
		}
		if txt, ok := ctx.Text(g); !ok || txt != "hello iso" {
			t.Fatalf("greeting after GC = %q, %v", txt, ok)
		}
	}); err != nil {
		t.Fatalf("second Enter() error = %v", err)
	}

	// Unrooting invalidates the handle.
	ls.Unroot([]Root{pinned})
	if err := ls.Enter(func(ctx *HostCtx) {
		if _, ok := ctx.Resolve(pinned); ok {
			t.Fatal("unrooted handle still resolved")
		}
	}); err != nil {
		t.Fatalf("third Enter() error = %v", err)
	}

	// Verify logs, HeapBytes, and typed host data.
	if logs := ls.TakeLogs(); !slices.Equal(logs, []string{"hi iso"}) {
		t.Fatalf("TakeLogs() = %v, want [hi iso]", logs)
	}
	if ls.HeapBytes() == 0 {
		t.Fatal("HeapBytes() = 0, want > 0")
	}

	type counter struct{ n int }
	ls.SetData(counter{n: 5})
	if !ls.WithDataMut(reflect.TypeFor[counter](), func(p *any) {
		c := (*p).(counter)
		c.n += 3
		*p = c
	}) {
		t.Fatal("WithDataMut returned false")
	}
	var got int
	if !ls.WithData(reflect.TypeFor[counter](), func(v any) { got = v.(counter).n }) || got != 8 {
		t.Fatalf("WithData() = %d, want 8", got)
	}
}

func TestLiveSessionPanicBecomesFatal(t *testing.T) {
	// A host panic inside Enter marks the session fatal instead of unwinding.
	ls := NewLiveSession(engine.SessionConfig{})
	defer ls.Close()

	err := ls.Enter(func(*HostCtx) { panic("boom") })
	if err == nil || !ls.IsFatal() {
		t.Fatalf("Enter panic = %v, IsFatal=%v", err, ls.IsFatal())
	}
}

func TestLiveSessionEnterUnrootedLocalUnderStressGC(t *testing.T) {
	// Holding unrooted Val locals across ctx.Eval and ctx.Call inside Enter must stay safe under StressCollect(true).
	ls, err := StartLiveSession(`
		function churn(n) {
			let acc = "";
			for (let i = 0; i < n; i++) {
				acc = "tmp-" + i;
				({ a: i, b: [i, i + 1] });
			}
			return acc;
		}
	`, engine.SessionConfig{Limits: vm.Limits{Collect: true}})
	if err != nil {
		t.Fatalf("StartLiveSession() error = %v", err)
	}
	defer ls.Close()

	ls.VM().StressCollect(true)
	if err := ls.Enter(func(ctx *HostCtx) {
		// Create unrooted local values and hold them across allocating JS calls.
		obj := ctx.Object()
		label := ctx.String("keep-me-alive")
		if err := ctx.Set(obj, "label", label); err != nil {
			t.Fatalf("Set(label) error = %v", err)
		}

		if _, err := ctx.Eval(`for (let i = 0; i < 200; i++) ({ k: "v" + i })`); err != nil {
			t.Fatalf("Eval(churn) error = %v", err)
		}
		fn, err := ctx.GetGlobal("churn")
		if err != nil {
			t.Fatalf("GetGlobal(churn) error = %v", err)
		}
		if _, err := ctx.Call(fn, Undefined(), []Val{Num(200)}); err != nil {
			t.Fatalf("Call(churn) error = %v", err)
		}

		// Verify the unrooted locals were neither collected nor ruined.
		got, err := ctx.Get(obj, "label")
		if err != nil {
			t.Fatalf("Get(label) after churn error = %v", err)
		}
		if txt, ok := ctx.Text(got); !ok || txt != "keep-me-alive" {
			t.Fatalf("obj.label = %q (%v), want keep-me-alive", txt, ok)
		}
		if txt, ok := ctx.Text(label); !ok || txt != "keep-me-alive" {
			t.Fatalf("local label = %q (%v), want keep-me-alive", txt, ok)
		}
	}); err != nil {
		t.Fatalf("Enter() error = %v", err)
	}

	if _, gcErr := ls.VM().CollectStats(); gcErr != nil {
		t.Fatalf("CollectStats() error = %v", gcErr)
	}
}
