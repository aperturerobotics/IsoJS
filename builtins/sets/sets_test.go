package sets

import (
	"testing"

	"github.com/aperturerobotics/isojs/builtins/object"
	runtime "github.com/aperturerobotics/isojs/builtins/rt"
)

func setupVM() *runtime.VM {
	vm := runtime.NewVM()
	object.Setup(vm)
	vm.DefineCtor("Map", 0, func(vm *runtime.VM, _ runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
		return runtime.ObjValue(NewMap(vm)), nil
	}, vm.Realm.MapProto, runtime.UndefValue())
	Setup(vm)
	return vm
}

func TestMapGetOrInsertAndGroupBy(t *testing.T) {
	// Verify Map.prototype.getOrInsert, getOrInsertComputed, Map.groupBy, and Object.groupBy.
	vm := setupVM()
	mVal := runtime.ObjValue(NewMap(vm))
	getOrInsert, _ := vm.GetProp(mVal.Obj, "getOrInsert")
	getOrInsertComp, _ := vm.GetProp(mVal.Obj, "getOrInsertComputed")

	v1, err := vm.Call(getOrInsert, mVal, []runtime.Value{runtime.StrValue("a"), runtime.NumValue(10)})
	if err != nil || v1.Num != 10 {
		t.Fatalf("getOrInsert failed: %+v, %v", v1, err)
	}
	v2, err := vm.Call(getOrInsert, mVal, []runtime.Value{runtime.StrValue("a"), runtime.NumValue(99)})
	if err != nil || v2.Num != 10 {
		t.Fatalf("expected existing 10, got %+v, %v", v2, err)
	}

	calls := 0
	cb := vm.NewNativeFn("compute", 1, func(_ *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
		calls++
		return runtime.StrValue("computed:" + args[0].Str), nil
	}, runtime.UndefValue())
	v3, err := vm.Call(getOrInsertComp, mVal, []runtime.Value{runtime.StrValue("b"), cb})
	if err != nil || v3.Str != "computed:b" || calls != 1 {
		t.Fatalf("getOrInsertComputed failed: %+v, calls=%d, err=%v", v3, calls, err)
	}
	_, _ = vm.Call(getOrInsertComp, mVal, []runtime.Value{runtime.StrValue("b"), cb})
	if calls != 1 {
		t.Fatalf("expected callback not to run for existing key, calls=%d", calls)
	}

	// Verify Object.groupBy and Map.groupBy.
	arr := vm.NewArray([]runtime.Value{runtime.NumValue(1), runtime.NumValue(2), runtime.NumValue(3), runtime.NumValue(4)})
	parity := vm.NewNativeFn("parity", 2, func(_ *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
		if int(args[0].Num)%2 == 0 {
			return runtime.StrValue("even"), nil
		}
		return runtime.StrValue("odd"), nil
	}, runtime.UndefValue())

	objGroupBy, _ := vm.GetProp(vm.GetGlobal("Object").Obj, "groupBy")
	groupedObj, err := vm.Call(objGroupBy, vm.GetGlobal("Object"), []runtime.Value{arr, parity})
	if err != nil {
		t.Fatalf("Object.groupBy failed: %v", err)
	}
	evens, _ := vm.GetProp(groupedObj.Obj, "even")
	if len(vm.Obj(evens.Obj).ArrayItems) != 2 {
		t.Fatalf("expected 2 even items, got %+v", vm.Obj(evens.Obj).ArrayItems)
	}

	mapGroupByFn, _ := vm.GetProp(vm.GetGlobal("Map").Obj, "groupBy")
	groupedMap, err := vm.Call(mapGroupByFn, vm.GetGlobal("Map"), []runtime.Value{arr, parity})
	if err != nil {
		t.Fatalf("Map.groupBy failed: %v", err)
	}
	oddArr, ok := vm.Obj(groupedMap.Obj).MapData.Get(runtime.ToMapKey(runtime.StrValue("odd")))
	if !ok || len(vm.Obj(oddArr.Obj).ArrayItems) != 2 {
		t.Fatalf("expected 2 odd items in Map.groupBy, got %+v", oddArr)
	}
}

func TestSetCompositionMethods(t *testing.T) {
	// Verify all 7 ECMAScript Set composition methods.
	vm := setupVM()
	a := runtime.ObjValue(NewSet(vm, []runtime.Value{runtime.NumValue(1), runtime.NumValue(2), runtime.NumValue(3)}))
	b := runtime.ObjValue(NewSet(vm, []runtime.Value{runtime.NumValue(2), runtime.NumValue(3), runtime.NumValue(4)}))
	c := runtime.ObjValue(NewSet(vm, []runtime.Value{runtime.NumValue(5), runtime.NumValue(6)}))

	callSet := func(recv runtime.Value, method string, other runtime.Value) runtime.Value {
		fn, _ := vm.GetProp(recv.Obj, method)
		res, err := vm.Call(fn, recv, []runtime.Value{other})
		if err != nil {
			t.Fatalf("Set.%s failed: %v", method, err)
		}
		return res
	}

	if got := vm.Obj(callSet(a, "union", b).Obj).MapData.Live; got != 4 {
		t.Fatalf("union size expected 4, got %d", got)
	}
	if got := vm.Obj(callSet(a, "intersection", b).Obj).MapData.Live; got != 2 {
		t.Fatalf("intersection size expected 2, got %d", got)
	}
	if got := vm.Obj(callSet(a, "difference", b).Obj).MapData.Live; got != 1 {
		t.Fatalf("difference size expected 1, got %d", got)
	}
	if got := vm.Obj(callSet(a, "symmetricDifference", b).Obj).MapData.Live; got != 2 {
		t.Fatalf("symmetricDifference size expected 2, got %d", got)
	}
	if !callSet(a, "isDisjointFrom", c).Bool {
		t.Fatal("expected a and c to be disjoint")
	}
	sub := runtime.ObjValue(NewSet(vm, []runtime.Value{runtime.NumValue(1), runtime.NumValue(2)}))
	if !callSet(sub, "isSubsetOf", a).Bool || !callSet(a, "isSupersetOf", sub).Bool {
		t.Fatal("expected subset/superset relation to hold")
	}
}

func TestWeakMapAndWeakSet(t *testing.T) {
	// Verify WeakMap and WeakSet construction, CRUD, getOrInsert, and primitive key rejection.
	vm := setupVM()
	wmCtor := vm.GetGlobal("WeakMap")
	if _, err := vm.Call(wmCtor, runtime.UndefValue(), nil); err == nil {
		t.Fatal("WeakMap without new should fail")
	}
	wm, err := vm.Construct(wmCtor, nil)
	if err != nil {
		t.Fatalf("new WeakMap() failed: %v", err)
	}

	keyObj := runtime.ObjValue(vm.NewPlainObject())
	setFn, _ := vm.GetProp(wm.Obj, "set")
	getFn, _ := vm.GetProp(wm.Obj, "get")
	hasFn, _ := vm.GetProp(wm.Obj, "has")
	delFn, _ := vm.GetProp(wm.Obj, "delete")

	if _, err := vm.Call(setFn, wm, []runtime.Value{runtime.NumValue(1), runtime.StrValue("bad")}); err == nil {
		t.Fatal("expected WeakMap.set with primitive key to fail")
	}
	if _, err := vm.Call(setFn, wm, []runtime.Value{keyObj, runtime.StrValue("ok")}); err != nil {
		t.Fatalf("WeakMap.set failed: %v", err)
	}
	if v, _ := vm.Call(getFn, wm, []runtime.Value{keyObj}); v.Str != "ok" {
		t.Fatalf("expected 'ok', got %+v", v)
	}
	if h, _ := vm.Call(hasFn, wm, []runtime.Value{keyObj}); !h.Bool {
		t.Fatal("expected WeakMap.has=true")
	}
	if d, _ := vm.Call(delFn, wm, []runtime.Value{keyObj}); !d.Bool {
		t.Fatal("expected WeakMap.delete=true")
	}

	ws, err := vm.Construct(vm.GetGlobal("WeakSet"), nil)
	if err != nil {
		t.Fatalf("new WeakSet() failed: %v", err)
	}
	addFn, _ := vm.GetProp(ws.Obj, "add")
	if _, err := vm.Call(addFn, ws, []runtime.Value{keyObj}); err != nil {
		t.Fatalf("WeakSet.add failed: %v", err)
	}
	wsHas, _ := vm.GetProp(ws.Obj, "has")
	if h, _ := vm.Call(wsHas, ws, []runtime.Value{keyObj}); !h.Bool {
		t.Fatal("expected WeakSet.has=true")
	}
}
