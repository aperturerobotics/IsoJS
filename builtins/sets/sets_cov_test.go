package sets

import (
	"math"
	"testing"

	runtime "github.com/aperturerobotics/isojs/builtins/rt"
)

func n(v float64) runtime.Value { return runtime.NumValue(v) }

func nums(vs ...float64) []runtime.Value {
	out := make([]runtime.Value, len(vs))
	for i, v := range vs {
		out[i] = n(v)
	}
	return out
}

func invoke(vm *runtime.VM, recv runtime.Value, method string, args ...runtime.Value) (runtime.Value, error) {
	fn, err := vm.GetProp(recv.Obj, method)
	if err != nil {
		return runtime.UndefValue(), err
	}
	return vm.Call(fn, recv, args)
}

func mustInvoke(t *testing.T, vm *runtime.VM, recv runtime.Value, method string, args ...runtime.Value) runtime.Value {
	t.Helper()
	v, err := invoke(vm, recv, method, args...)
	if err != nil {
		t.Fatalf("%s failed: %v", method, err)
	}
	return v
}

func native(vm *runtime.VM, f func(args []runtime.Value) (runtime.Value, error)) runtime.Value {
	return vm.NewNativeFn("fn", 1, func(_ *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
		return f(args)
	}, runtime.UndefValue())
}

// setLike builds a generic Set-like record backed by the given numbers.
func setLike(vm *runtime.VM, size float64, members ...float64) runtime.Value {
	id := vm.NewPlainObject()
	o := vm.Obj(id)
	o.SetOwn("size", n(size), runtime.PropDefault)
	o.SetOwn("has", native(vm, func(args []runtime.Value) (runtime.Value, error) {
		for _, m := range members {
			if args[0].Num == m {
				return runtime.BoolValue(true), nil
			}
		}
		return runtime.BoolValue(false), nil
	}), runtime.PropDefault)
	o.SetOwn("keys", native(vm, func([]runtime.Value) (runtime.Value, error) {
		return vm.NewArray(nums(members...)), nil
	}), runtime.PropDefault)
	return runtime.ObjValue(id)
}

func setSize(vm *runtime.VM, v runtime.Value) int { return vm.Obj(v.Obj).MapData.Live }

func TestSetCompositionWithSetLikes(t *testing.T) {
	vm := setupVM()
	big := runtime.ObjValue(NewSet(vm, nums(1, 2, 3, 4, 5, math.Copysign(0, -1))))
	small := setLike(vm, 2, 2, 9)

	// Self larger than other exercises the key-iteration branches.
	cases := []struct {
		method string
		other  runtime.Value
		size   int
		truth  *bool
	}{
		{"union", small, 7, nil},
		{"intersection", small, 1, nil},
		{"difference", small, 5, nil},
		{"symmetricDifference", setLike(vm, 3, 2, 2, 9), 6, nil},
	}
	for _, c := range cases {
		if got := setSize(vm, mustInvoke(t, vm, big, c.method, c.other)); got != c.size {
			t.Fatalf("%s size = %d, want %d", c.method, got, c.size)
		}
	}
	if mustInvoke(t, vm, big, "isDisjointFrom", small).Bool {
		t.Fatal("big and small share 2")
	}
	if !mustInvoke(t, vm, big, "isDisjointFrom", setLike(vm, 1, 42)).Bool {
		t.Fatal("big and {42} are disjoint")
	}
	if mustInvoke(t, vm, big, "isSubsetOf", small).Bool {
		t.Fatal("larger set cannot be a subset")
	}
	if mustInvoke(t, vm, big, "isSupersetOf", small).Bool {
		t.Fatal("big does not contain 9")
	}
	if !mustInvoke(t, vm, big, "isSupersetOf", setLike(vm, 2, 1, 0)).Bool {
		t.Fatal("big contains 1 and 0")
	}
	if mustInvoke(t, vm, big, "isSupersetOf", setLike(vm, 99)).Bool {
		t.Fatal("size larger than self cannot be a subset")
	}

	// Self smaller than other exercises has()-based branches.
	tiny := runtime.ObjValue(NewSet(vm, nums(2, 7)))
	wide := setLike(vm, 10, 1, 2, 3)
	if got := setSize(vm, mustInvoke(t, vm, tiny, "intersection", wide)); got != 1 {
		t.Fatalf("tiny intersection = %d", got)
	}
	if got := setSize(vm, mustInvoke(t, vm, tiny, "difference", wide)); got != 1 {
		t.Fatalf("tiny difference = %d", got)
	}
	if mustInvoke(t, vm, tiny, "isSubsetOf", wide).Bool {
		t.Fatal("7 is not in wide")
	}
	if !mustInvoke(t, vm, runtime.ObjValue(NewSet(vm, nums(1))), "isSubsetOf", wide).Bool {
		t.Fatal("{1} is a subset of wide")
	}
	if mustInvoke(t, vm, tiny, "isDisjointFrom", wide).Bool {
		t.Fatal("tiny and wide share 2")
	}
	if !mustInvoke(t, vm, runtime.ObjValue(NewSet(vm, nums(8))), "isDisjointFrom", wide).Bool {
		t.Fatal("{8} and wide are disjoint")
	}

	// has() errors propagate from every has-based method.
	boom := vm.NewPlainObject()
	vm.Obj(boom).SetOwn("size", n(100), runtime.PropDefault)
	vm.Obj(boom).SetOwn("has", native(vm, func([]runtime.Value) (runtime.Value, error) {
		return runtime.UndefValue(), vm.TypeError("has failed")
	}), runtime.PropDefault)
	vm.Obj(boom).SetOwn("keys", native(vm, func([]runtime.Value) (runtime.Value, error) {
		return vm.NewArray(nil), nil
	}), runtime.PropDefault)
	for _, m := range []string{"intersection", "difference", "isSubsetOf", "isDisjointFrom"} {
		if _, err := invoke(vm, tiny, m, runtime.ObjValue(boom)); err == nil {
			t.Fatalf("%s should propagate has() error", m)
		}
	}

	// Invalid receivers and set-like records.
	badRecords := []runtime.Value{
		n(1),
		setLike(vm, math.NaN()),
		setLike(vm, -1),
	}
	noHas := vm.NewPlainObject()
	vm.Obj(noHas).SetOwn("size", n(1), runtime.PropDefault)
	badRecords = append(badRecords, runtime.ObjValue(noHas))
	noKeys := vm.NewPlainObject()
	vm.Obj(noKeys).SetOwn("size", n(1), runtime.PropDefault)
	vm.Obj(noKeys).SetOwn("has", native(vm, func([]runtime.Value) (runtime.Value, error) { return runtime.BoolValue(false), nil }), runtime.PropDefault)
	badRecords = append(badRecords, runtime.ObjValue(noKeys))
	keysThrow := vm.NewPlainObject()
	vm.Obj(keysThrow).SetOwn("size", n(1), runtime.PropDefault)
	vm.Obj(keysThrow).SetOwn("has", native(vm, func([]runtime.Value) (runtime.Value, error) { return runtime.BoolValue(false), nil }), runtime.PropDefault)
	vm.Obj(keysThrow).SetOwn("keys", native(vm, func([]runtime.Value) (runtime.Value, error) {
		return runtime.UndefValue(), vm.TypeError("keys failed")
	}), runtime.PropDefault)
	badRecords = append(badRecords, runtime.ObjValue(keysThrow))
	for i, rec := range badRecords {
		if _, err := invoke(vm, tiny, "union", rec); err == nil {
			t.Fatalf("bad record %d should be rejected", i)
		}
	}
	unionFn, _ := vm.GetProp(tiny.Obj, "union")
	if _, err := vm.Call(unionFn, runtime.ObjValue(NewMap(vm)), []runtime.Value{tiny}); err == nil {
		t.Fatal("union on a Map receiver should fail")
	}
	if _, err := vm.Call(unionFn, n(1), []runtime.Value{tiny}); err == nil {
		t.Fatal("union on a primitive receiver should fail")
	}
}

func TestMapAdditionsEdgeCases(t *testing.T) {
	vm := setupVM()
	m := runtime.ObjValue(NewMap(vm))

	// -0 and +0 are the same key.
	mustInvoke(t, vm, m, "getOrInsert", n(math.Copysign(0, -1)), runtime.StrValue("zero"))
	if v := mustInvoke(t, vm, m, "getOrInsert", n(0), runtime.StrValue("other")); v.Str != "zero" {
		t.Fatalf("getOrInsert(+0) = %+v", v)
	}
	if _, err := invoke(vm, m, "getOrInsertComputed", n(1), n(2)); err == nil {
		t.Fatal("getOrInsertComputed with non-callable should fail")
	}
	failing := native(vm, func([]runtime.Value) (runtime.Value, error) { return runtime.UndefValue(), vm.TypeError("nope") })
	if _, err := invoke(vm, m, "getOrInsertComputed", n(5), failing); err == nil {
		t.Fatal("getOrInsertComputed should propagate callback errors")
	}
	getOrInsert, _ := vm.GetProp(m.Obj, "getOrInsert")
	if _, err := vm.Call(getOrInsert, runtime.ObjValue(NewSet(vm, nil)), []runtime.Value{n(1)}); err == nil {
		t.Fatal("getOrInsert on a Set should fail")
	}
	getOrInsertComputed, _ := vm.GetProp(m.Obj, "getOrInsertComputed")
	if _, err := vm.Call(getOrInsertComputed, n(1), []runtime.Value{n(1), failing}); err == nil {
		t.Fatal("getOrInsertComputed on a primitive should fail")
	}

	// groupBy validation and error propagation.
	mapCtor, objCtor := vm.GetGlobal("Map"), vm.GetGlobal("Object")
	items := vm.NewArray(nums(1, 2, 3))
	for _, ctor := range []runtime.Value{mapCtor, objCtor} {
		if _, err := invoke(vm, ctor, "groupBy", items, n(1)); err == nil {
			t.Fatal("groupBy with non-callable should fail")
		}
		if _, err := invoke(vm, ctor, "groupBy", items, failing); err == nil {
			t.Fatal("groupBy should propagate callback errors")
		}
	}
	symKey := native(vm, func([]runtime.Value) (runtime.Value, error) { return runtime.SymValue(runtime.SymIterator), nil })
	// Symbol keys cannot become property names on the grouped object.
	_, _ = invoke(vm, objCtor, "groupBy", items, symKey)
	byIndex := native(vm, func(args []runtime.Value) (runtime.Value, error) { return n(math.Mod(args[1].Num, 2)), nil })
	grouped := mustInvoke(t, vm, mapCtor, "groupBy", items, byIndex)
	if got := vm.Obj(grouped.Obj).MapData.Live; got != 2 {
		t.Fatalf("Map.groupBy group count = %d", got)
	}
	arrayLike := vm.NewPlainObject()
	vm.Obj(arrayLike).SetOwn("length", n(2), runtime.PropDefault)
	vm.Obj(arrayLike).SetOwn("0", runtime.StrValue("a"), runtime.PropDefault)
	vm.Obj(arrayLike).SetOwn("1", runtime.StrValue("b"), runtime.PropDefault)
	same := native(vm, func([]runtime.Value) (runtime.Value, error) { return runtime.StrValue("k"), nil })
	objGrouped := mustInvoke(t, vm, objCtor, "groupBy", runtime.ObjValue(arrayLike), same)
	k, _ := vm.GetProp(objGrouped.Obj, "k")
	if len(vm.Obj(k.Obj).ArrayItems) != 2 {
		t.Fatalf("Object.groupBy(array-like) = %+v", vm.Obj(k.Obj).ArrayItems)
	}
	if vm.Obj(objGrouped.Obj).Proto != 0 {
		t.Fatal("Object.groupBy result should have a null prototype")
	}
}

func TestWeakCollectionsEdgeCases(t *testing.T) {
	vm := setupVM()
	undef := runtime.UndefValue()
	k1 := runtime.ObjValue(vm.NewPlainObject())
	k2 := runtime.SymValue(runtime.SymIterator)

	// Constructors with initial entries.
	pair := vm.NewArray([]runtime.Value{k1, runtime.StrValue("v1")})
	wm, err := vm.Construct(vm.GetGlobal("WeakMap"), []runtime.Value{vm.NewArray([]runtime.Value{pair})})
	if err != nil {
		t.Fatalf("new WeakMap(entries) failed: %v", err)
	}
	if v := mustInvoke(t, vm, wm, "get", k1); v.Str != "v1" {
		t.Fatalf("WeakMap initial get = %+v", v)
	}
	for _, bad := range []runtime.Value{
		vm.NewArray([]runtime.Value{n(1)}),
		vm.NewArray([]runtime.Value{vm.NewArray(nums(1, 2))}),
	} {
		if _, err := vm.Construct(vm.GetGlobal("WeakMap"), []runtime.Value{bad}); err == nil {
			t.Fatal("WeakMap with invalid entries should fail")
		}
	}
	ws, err := vm.Construct(vm.GetGlobal("WeakSet"), []runtime.Value{vm.NewArray([]runtime.Value{k1, k2})})
	if err != nil {
		t.Fatalf("new WeakSet(values) failed: %v", err)
	}
	if !mustInvoke(t, vm, ws, "has", k2).Bool {
		t.Fatal("WeakSet should hold symbol keys")
	}
	if _, err := vm.Construct(vm.GetGlobal("WeakSet"), []runtime.Value{vm.NewArray(nums(1))}); err == nil {
		t.Fatal("WeakSet with primitive values should fail")
	}
	if _, err := vm.Call(vm.GetGlobal("WeakSet"), undef, nil); err == nil {
		t.Fatal("WeakSet without new should fail")
	}

	// Primitive keys are rejected or ignored.
	if v := mustInvoke(t, vm, wm, "get", n(1)); !v.IsUndef() {
		t.Fatal("get(primitive) should be undefined")
	}
	if v := mustInvoke(t, vm, wm, "get", runtime.ObjValue(vm.NewPlainObject())); !v.IsUndef() {
		t.Fatal("get(missing) should be undefined")
	}
	for _, m := range []string{"has", "delete"} {
		if mustInvoke(t, vm, wm, m, n(1)).Bool {
			t.Fatalf("%s(primitive) should be false", m)
		}
		if mustInvoke(t, vm, ws, m, runtime.StrValue("s")).Bool {
			t.Fatalf("WeakSet %s(primitive) should be false", m)
		}
	}
	if _, err := invoke(vm, ws, "add", n(1)); err == nil {
		t.Fatal("WeakSet.add(primitive) should fail")
	}
	if !mustInvoke(t, vm, ws, "delete", k1).Bool || mustInvoke(t, vm, ws, "has", k1).Bool {
		t.Fatal("WeakSet.delete should remove the value")
	}

	// getOrInsert / getOrInsertComputed.
	k3 := runtime.ObjValue(vm.NewPlainObject())
	if v := mustInvoke(t, vm, wm, "getOrInsert", k3, n(3)); v.Num != 3 {
		t.Fatalf("getOrInsert new = %+v", v)
	}
	if v := mustInvoke(t, vm, wm, "getOrInsert", k3, n(4)); v.Num != 3 {
		t.Fatalf("getOrInsert existing = %+v", v)
	}
	if _, err := invoke(vm, wm, "getOrInsert", n(1), n(1)); err == nil {
		t.Fatal("getOrInsert(primitive) should fail")
	}
	calls := 0
	compute := native(vm, func([]runtime.Value) (runtime.Value, error) { calls++; return n(10), nil })
	k4 := runtime.ObjValue(vm.NewPlainObject())
	if v := mustInvoke(t, vm, wm, "getOrInsertComputed", k4, compute); v.Num != 10 {
		t.Fatalf("getOrInsertComputed new = %+v", v)
	}
	if v := mustInvoke(t, vm, wm, "getOrInsertComputed", k4, compute); v.Num != 10 || calls != 1 {
		t.Fatalf("getOrInsertComputed existing = %+v calls=%d", v, calls)
	}
	if _, err := invoke(vm, wm, "getOrInsertComputed", n(1), compute); err == nil {
		t.Fatal("getOrInsertComputed(primitive) should fail")
	}
	if _, err := invoke(vm, wm, "getOrInsertComputed", k4, n(1)); err == nil {
		t.Fatal("getOrInsertComputed(non-callable) should fail")
	}
	failing := native(vm, func([]runtime.Value) (runtime.Value, error) { return undef, vm.TypeError("nope") })
	if _, err := invoke(vm, wm, "getOrInsertComputed", runtime.ObjValue(vm.NewPlainObject()), failing); err == nil {
		t.Fatal("getOrInsertComputed should propagate callback errors")
	}

	// Incompatible receivers.
	plainRecv := runtime.ObjValue(vm.NewPlainObject())
	for _, c := range []struct {
		holder runtime.Value
		method string
	}{
		{wm, "get"}, {wm, "set"}, {wm, "has"}, {wm, "delete"}, {wm, "getOrInsert"}, {wm, "getOrInsertComputed"},
		{ws, "add"},
	} {
		fn, _ := vm.GetProp(c.holder.Obj, c.method)
		if _, err := vm.Call(fn, plainRecv, []runtime.Value{k1, compute}); err == nil {
			t.Fatalf("%s on a plain object should fail", c.method)
		}
		if _, err := vm.Call(fn, n(1), []runtime.Value{k1, compute}); err == nil {
			t.Fatalf("%s on a primitive should fail", c.method)
		}
	}
}

func TestSetLikeLazyKeysAndErrors(t *testing.T) {
	// Set up a VM and a small Set to test lazy keys() and error propagation.
	vm := setupVM()
	a := runtime.ObjValue(NewSet(vm, []runtime.Value{runtime.NumValue(1), runtime.NumValue(2)}))

	// Verify keys() is not called by isSubsetOf when has() suffices.
	keysCalled := 0
	lazy := vm.NewPlainObject()
	vm.Obj(lazy).SetOwn("size", runtime.NumValue(5), runtime.PropDefault)
	vm.Obj(lazy).SetOwn("has", vm.NewNativeFn("has", 1, func(_ *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
		return runtime.BoolValue(runtime.Arg(args, 0).Num == 1 || runtime.Arg(args, 0).Num == 2), nil
	}, runtime.UndefValue()), runtime.PropDefault)
	vm.Obj(lazy).SetOwn("keys", vm.NewNativeFn("keys", 0, func(vm *runtime.VM, _ runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
		keysCalled++
		return vm.NewArray(nil), nil
	}, runtime.UndefValue()), runtime.PropDefault)

	if v := mustInvoke(t, vm, a, "isSubsetOf", runtime.ObjValue(lazy)); !v.Bool || keysCalled != 0 {
		t.Fatalf("isSubsetOf = %+v, keysCalled = %d (want true, 0)", v, keysCalled)
	}

	// Verify keys() errors propagate across methods that iterate other's keys.
	bad := vm.NewPlainObject()
	vm.Obj(bad).SetOwn("size", runtime.NumValue(1), runtime.PropDefault)
	vm.Obj(bad).SetOwn("has", vm.NewNativeFn("has", 1, func(_ *runtime.VM, _ runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
		return runtime.BoolValue(true), nil
	}, runtime.UndefValue()), runtime.PropDefault)
	vm.Obj(bad).SetOwn("keys", vm.NewNativeFn("keys", 0, func(vm *runtime.VM, _ runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
		return runtime.UndefValue(), vm.TypeError("keys boom")
	}, runtime.UndefValue()), runtime.PropDefault)

	for _, method := range []string{"union", "intersection", "difference", "symmetricDifference", "isSupersetOf", "isDisjointFrom"} {
		if _, err := invoke(vm, a, method, runtime.ObjValue(bad)); err == nil {
			t.Fatalf("Set.prototype.%s should propagate keys() error", method)
		}
	}
}
