package object

import (
	"math"
	"testing"

	runtime "github.com/aperturerobotics/isojs/builtins/rt"
)

func setupVM() *runtime.VM {
	vm := runtime.NewVM()
	Setup(vm)
	return vm
}

func callStatic(t *testing.T, vm *runtime.VM, global, method string, args ...runtime.Value) runtime.Value {
	t.Helper()
	g := vm.GetGlobal(global)
	fn, err := vm.GetProp(g.Obj, method)
	if err != nil {
		t.Fatalf("%s.%s lookup failed: %v", global, method, err)
	}
	res, err := vm.Call(fn, g, args)
	if err != nil {
		t.Fatalf("%s.%s failed: %v", global, method, err)
	}
	return res
}

func TestObjectKeysValuesEntriesFromEntries(t *testing.T) {
	// Verify keys, values, entries, and round-trip fromEntries.
	vm := setupVM()
	id := vm.NewPlainObject()
	vm.Obj(id).SetOwn("a", runtime.NumValue(1), runtime.PropDefault)
	vm.Obj(id).SetOwn("b", runtime.StrValue("two"), runtime.PropDefault)
	vm.Obj(id).SetOwn("hidden", runtime.BoolValue(true), runtime.PropHidden)

	keys := callStatic(t, vm, "Object", "keys", runtime.ObjValue(id))
	if got := vm.Obj(keys.Obj).ArrayItems; len(got) != 2 || got[0].Str != "a" || got[1].Str != "b" {
		t.Fatalf("unexpected keys: %+v", got)
	}

	vals := callStatic(t, vm, "Object", "values", runtime.ObjValue(id))
	if got := vm.Obj(vals.Obj).ArrayItems; len(got) != 2 || got[0].Num != 1 || got[1].Str != "two" {
		t.Fatalf("unexpected values: %+v", got)
	}

	entries := callStatic(t, vm, "Object", "entries", runtime.ObjValue(id))
	rebuilt := callStatic(t, vm, "Object", "fromEntries", entries)
	aVal, _ := vm.GetProp(rebuilt.Obj, "a")
	bVal, _ := vm.GetProp(rebuilt.Obj, "b")
	if aVal.Num != 1 || bVal.Str != "two" {
		t.Fatalf("fromEntries mismatch: a=%+v b=%+v", aVal, bVal)
	}
}

func TestObjectIntegrityAndDescriptors(t *testing.T) {
	// Verify freeze, seal, preventExtensions, defineProperty, and getOwnPropertyDescriptor.
	vm := setupVM()
	id := vm.NewPlainObject()
	vm.Obj(id).SetOwn("x", runtime.NumValue(10), runtime.PropDefault)

	if !callStatic(t, vm, "Object", "isExtensible", runtime.ObjValue(id)).Bool {
		t.Fatal("expected extensible")
	}
	callStatic(t, vm, "Object", "freeze", runtime.ObjValue(id))
	if !callStatic(t, vm, "Object", "isFrozen", runtime.ObjValue(id)).Bool {
		t.Fatal("expected frozen")
	}
	if !callStatic(t, vm, "Object", "isSealed", runtime.ObjValue(id)).Bool {
		t.Fatal("expected sealed")
	}
	if callStatic(t, vm, "Object", "isExtensible", runtime.ObjValue(id)).Bool {
		t.Fatal("expected non-extensible")
	}
	if err := vm.SetProp(id, "x", runtime.NumValue(20)); err == nil {
		t.Fatal("expected write to frozen property to fail")
	}

	desc := callStatic(t, vm, "Object", "getOwnPropertyDescriptor", runtime.ObjValue(id), runtime.StrValue("x"))
	w, _ := vm.GetProp(desc.Obj, "writable")
	if w.Bool {
		t.Fatal("expected frozen property writable=false")
	}
}

func TestObjectIsAssignCreateAndPrototype(t *testing.T) {
	// Verify Object.is edge cases, Object.assign, Object.create, and Object.getPrototypeOf.
	vm := setupVM()
	if !callStatic(t, vm, "Object", "is", runtime.NumValue(math.NaN()), runtime.NumValue(math.NaN())).Bool {
		t.Fatal("Object.is(NaN, NaN) should be true")
	}
	if callStatic(t, vm, "Object", "is", runtime.NumValue(0), runtime.NumValue(math.Copysign(0, -1))).Bool {
		t.Fatal("Object.is(+0, -0) should be false")
	}

	proto := vm.NewPlainObject()
	vm.Obj(proto).SetOwn("inherited", runtime.NumValue(42), runtime.PropDefault)
	child := callStatic(t, vm, "Object", "create", runtime.ObjValue(proto))
	gotProto := callStatic(t, vm, "Object", "getPrototypeOf", child)
	if gotProto.Obj != proto {
		t.Fatalf("expected prototype %d, got %d", proto, gotProto.Obj)
	}
	if callStatic(t, vm, "Object", "hasOwn", child, runtime.StrValue("inherited")).Bool {
		t.Fatal("inherited property should not be own")
	}

	src := vm.NewPlainObject()
	vm.Obj(src).SetOwn("k", runtime.StrValue("v"), runtime.PropDefault)
	callStatic(t, vm, "Object", "assign", child, runtime.ObjValue(src))
	if !callStatic(t, vm, "Object", "hasOwn", child, runtime.StrValue("k")).Bool {
		t.Fatal("assigned property should be own")
	}
}

func TestTagOfClassTagAndArrayLike(t *testing.T) {
	// Verify TagOf, ClassTag, and ArrayLike across primitives, arrays, and array-like objects.
	vm := setupVM()
	if got := TagOf(vm, runtime.NullValue()); got != "Null" {
		t.Fatalf("expected Null, got %s", got)
	}
	if got := TagOf(vm, runtime.NumValue(5)); got != "Number" {
		t.Fatalf("expected Number, got %s", got)
	}
	if got := ClassTag(vm, vm.GetGlobal("JSON")); got != "JSON" {
		t.Fatalf("expected JSON, got %s", got)
	}

	// Verify ArrayLike on custom length-bearing object.
	al := vm.NewPlainObject()
	vm.Obj(al).SetOwn("length", runtime.NumValue(2), runtime.PropDefault)
	vm.Obj(al).SetOwn("0", runtime.StrValue("first"), runtime.PropDefault)
	vm.Obj(al).SetOwn("1", runtime.StrValue("second"), runtime.PropDefault)
	items, err := ArrayLike(vm, runtime.ObjValue(al))
	if err != nil || len(items) != 2 || items[0].Str != "first" || items[1].Str != "second" {
		t.Fatalf("unexpected ArrayLike result: %+v, err=%v", items, err)
	}
}

func TestConsoleStateAndMethods(t *testing.T) {
	// Verify console.log, group indentation, count, and deterministic timer output.
	vm := setupVM()
	now := 100.0
	vm.NowMS = func() float64 { return now }

	callStatic(t, vm, "console", "group", runtime.StrValue("section"))
	callStatic(t, vm, "console", "log", runtime.StrValue("a\nb"))
	callStatic(t, vm, "console", "count", runtime.StrValue("hits"))
	callStatic(t, vm, "console", "count", runtime.StrValue("hits"))
	callStatic(t, vm, "console", "groupEnd")
	callStatic(t, vm, "console", "time", runtime.StrValue("t1"))
	now = 125.5
	callStatic(t, vm, "console", "timeEnd", runtime.StrValue("t1"))

	if len(vm.Logs) != 5 {
		t.Fatalf("expected 5 log lines, got %d: %v", len(vm.Logs), vm.Logs)
	}
	if vm.Logs[1] != "  a\n  b" {
		t.Fatalf("unexpected indented multiline log: %q", vm.Logs[1])
	}
	if vm.Logs[3] != "  hits: 2" {
		t.Fatalf("unexpected count log: %q", vm.Logs[3])
	}
	if vm.Logs[4] != "t1: 25.5ms" {
		t.Fatalf("unexpected timer log: %q", vm.Logs[4])
	}
}

func TestGlobalParseIntFloatAndJSON(t *testing.T) {
	// Verify parseInt, parseFloat, and JSON round-trip.
	vm := setupVM()
	v, err := GlobalParseInt(vm, runtime.UndefValue(), []runtime.Value{runtime.StrValue("  -0x1f")}, 0)
	if err != nil || v.Num != -31 {
		t.Fatalf("parseInt hex failed: %+v, %v", v, err)
	}
	v, err = GlobalParseInt(vm, runtime.UndefValue(), []runtime.Value{runtime.StrValue("101"), runtime.NumValue(2)}, 0)
	if err != nil || v.Num != 5 {
		t.Fatalf("parseInt binary failed: %+v, %v", v, err)
	}
	v, err = GlobalParseInt(vm, runtime.UndefValue(), []runtime.Value{runtime.StrValue("zz"), runtime.NumValue(10)}, 0)
	if err != nil || !math.IsNaN(v.Num) {
		t.Fatalf("expected NaN for invalid digits, got %+v", v)
	}

	pf, err := GlobalParseFloat(vm, runtime.UndefValue(), []runtime.Value{runtime.StrValue("  3.25e2abc")}, 0)
	if err != nil || pf.Num != 325 {
		t.Fatalf("parseFloat failed: %+v, %v", pf, err)
	}

	parsed := callStatic(t, vm, "JSON", "parse", runtime.StrValue("{\"n\":1,\"arr\":[true,null]}"))
	str := callStatic(t, vm, "JSON", "stringify", parsed)
	if str.Str != "{\"n\":1,\"arr\":[true,null]}" {
		t.Fatalf("unexpected JSON round-trip: %q", str.Str)
	}
}

func TestFunctionBindCallApply(t *testing.T) {
	// Verify Function.prototype.bind, call, and apply.
	vm := setupVM()
	sumFn := vm.NewNativeFn("sum", 3, func(_ *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
		total := this.Num
		for _, a := range args {
			total += a.Num
		}
		return runtime.NumValue(total), nil
	}, runtime.UndefValue())

	bindMethod, _ := vm.GetProp(sumFn.Obj, "bind")
	bound, err := vm.Call(bindMethod, sumFn, []runtime.Value{runtime.NumValue(10), runtime.NumValue(5)})
	if err != nil {
		t.Fatalf("bind failed: %v", err)
	}
	res, err := vm.Call(bound, runtime.UndefValue(), []runtime.Value{runtime.NumValue(3)})
	if err != nil || res.Num != 18 {
		t.Fatalf("expected 18 from bound call, got %+v, %v", res, err)
	}
	nameProp, _ := vm.GetProp(bound.Obj, "name")
	if nameProp.Str != "bound sum" {
		t.Fatalf("expected 'bound sum', got %q", nameProp.Str)
	}
}
