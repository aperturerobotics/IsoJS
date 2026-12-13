package ops

import (
	"strings"
	"testing"
)

func TestBuiltInIteratorsAndIterateToVec(t *testing.T) {
	// Exercise array, string, Map, Set, and Arguments iteration.
	vm := NewVM()

	arr := vm.NewArray([]Value{NumVal(1), UninitVal(), NumVal(3)})
	if !vm.IsIterable(ObjVal(arr)) || !vm.IsIterable(vm.NewString("ab")) || vm.IsIterable(NumVal(5)) {
		t.Fatalf("IsIterable mismatch")
	}

	items, err := vm.IterateToVec(ObjVal(arr))
	if err != nil || len(items) != 3 || items[0].Num != 1 || items[1].Tag != TagUndef || items[2].Num != 3 {
		t.Fatalf("IterateToVec(array) = (%+v, %v)", items, err)
	}

	// String iteration splits by Unicode code points.
	strItems, err := vm.IterateToVec(vm.NewString("a😀b"))
	if err != nil || len(strItems) != 3 || vm.Atoms.Get(strItems[1].Str) != "😀" {
		t.Fatalf("IterateToVec(string) = (%+v, %v)", strItems, err)
	}

	// Set iteration yields values; Map iteration yields [k, v] pairs.
	setMap := NewMapData()
	k1 := vm.NewString("k1")
	k2 := vm.NewString("k2")
	setMap.Set(vm.MapKey(k1), k1, k1)
	setMap.Set(vm.MapKey(k2), k2, k2)
	setID := vm.Heap.Alloc(&Obj{Kind: KindSet, Proto: vm.Realm.ObjectProto, MapData: setMap})

	setItems, err := vm.IterateToVec(ObjVal(setID))
	if err != nil || len(setItems) != 2 || vm.Atoms.Get(setItems[0].Str) != "k1" {
		t.Fatalf("IterateToVec(Set) = (%+v, %v)", setItems, err)
	}

	mapData := NewMapData()
	mapData.Set(vm.MapKey(k1), k1, NumVal(10))
	mapID := vm.Heap.Alloc(&Obj{Kind: KindMap, Proto: vm.Realm.ObjectProto, MapData: mapData})
	mapIt, err := vm.GetIterator(ObjVal(mapID))
	if err != nil {
		t.Fatalf("GetIterator(Map) failed: %v", err)
	}
	pairVal, ok, err := vm.IterStep(mapIt)
	if err != nil || !ok || pairVal.Tag != TagObj {
		t.Fatalf("Map IterStep = (%v, %v, %v)", pairVal, ok, err)
	}
	if vm.GetObj(pairVal.ID, vm.Atoms.Intern("1")).Num != 10 {
		t.Fatalf("Map entry value != 10")
	}
	if _, ok, err := vm.IterStep(mapIt); err != nil || ok {
		t.Fatalf("expected exhausted Map iterator")
	}

	// Non-iterable error wording varies by iteration context.
	if _, err := vm.GetIteratorIn(NumVal(1), IterDestructure); err == nil || !strings.Contains(err.Error(), "destructuring") {
		t.Fatalf("expected destructuring error, got %v", err)
	}
	notItVal := vm.NotIterable(NullVal(), IterSpread)
	if !strings.Contains(vm.ErrorText(notItVal), "Spread") {
		t.Fatalf("NotIterable(IterSpread) = %q", vm.ErrorText(notItVal))
	}
}

func TestCustomIteratorRecordNextStepAndClose(t *testing.T) {
	// Build a custom iterable with Symbol.iterator, next(), and return().
	vm := NewVM()
	count := 0
	closed := false

	iterObj := vm.NewOrdinary()
	nextFn := vm.NewNative("next", 0, func(vm *VM, _ Value, _ []Value) (Value, error) {
		if count >= 2 {
			return vm.iterResult(UndefVal(), true), nil
		}
		count++
		return vm.iterResult(NumVal(float64(count*10)), false), nil
	})
	retFn := vm.NewNative("return", 0, func(vm *VM, _ Value, _ []Value) (Value, error) {
		closed = true
		return vm.iterResult(UndefVal(), true), nil
	})
	vm.Define(iterObj, vm.Names.Next, ObjVal(nextFn))
	vm.Define(iterObj, vm.Names.Return, ObjVal(retFn))

	iterable := vm.NewOrdinary()
	symIterFn := vm.NewNative("iterator", 0, func(_ *VM, _ Value, _ []Value) (Value, error) {
		return ObjVal(iterObj), nil
	})
	vm.Define(iterable, SymIterator, ObjVal(symIterFn))

	// RecordNext returns next for custom iterators and Undef for built-in ones.
	it, err := vm.GetIterator(ObjVal(iterable))
	if err != nil {
		t.Fatalf("GetIterator(custom) failed: %v", err)
	}
	recNext, err := vm.RecordNext(it)
	if err != nil || recNext.ID != nextFn {
		t.Fatalf("RecordNext(custom) = (%v, %v), want nextFn", recNext, err)
	}

	v1, ok, err := vm.IterStepWith(it, recNext)
	if err != nil || !ok || v1.Num != 10 {
		t.Fatalf("step 1 = (%v, %v, %v)", v1, ok, err)
	}
	if err := vm.IterClose(it); err != nil || !closed {
		t.Fatalf("IterClose = (%v, closed=%v)", err, closed)
	}

	// IterResultParts validates object results and extracts (value, done).
	resObj := vm.iterResult(NumVal(55), false)
	pv, done, err := vm.IterResultParts(resObj, ReqNext)
	if err != nil || done || pv.Num != 55 {
		t.Fatalf("IterResultParts = (%v, %v, %v)", pv, done, err)
	}
	if _, _, err := vm.IterResultParts(NumVal(1), ReqNext); err == nil {
		t.Fatalf("expected error for non-object IterResultParts")
	}
}

func TestSyncDelegateAsyncIteratorAndAsyncClose(t *testing.T) {
	// Exercise SyncDelegateStep, DelegateCall, GetAsyncIterator, and AsyncClose.
	vm := NewVM()

	// SyncDelegateStep on built-in array iterator.
	arr := vm.NewArray([]Value{NumVal(7)})
	arrIt, err := vm.GetIterator(ObjVal(arr))
	if err != nil {
		t.Fatalf("GetIterator(arr) failed: %v", err)
	}
	step, err := vm.SyncDelegateStep(arrIt, ReqNext, UndefVal())
	if err != nil || !step.Handled || step.Done || step.Val.Num != 7 {
		t.Fatalf("SyncDelegateStep(next) = (%+v, %v)", step, err)
	}
	missing, err := vm.SyncDelegateStep(arrIt, ReqThrow, UndefVal())
	if err != nil || !missing.Handled || !missing.MethodMissing {
		t.Fatalf("SyncDelegateStep(throw) = (%+v, %v)", missing, err)
	}

	// GetAsyncIterator adapts a synchronous array into an AsyncFromSync iterator.
	var resolvedVal Value
	vm.Hooks.ResolvePromise = func(_ *VM, _ ID, val Value) {
		resolvedVal = val
	}
	asyncIt, err := vm.GetAsyncIterator(ObjVal(arr), IterForAwait, 0)
	if err != nil || asyncIt.Tag != TagObj || vm.Heap.Get(asyncIt.ID).Kind != KindAsyncFromSync {
		t.Fatalf("GetAsyncIterator(arr) = (%v, %v)", asyncIt, err)
	}
	promVal, called, err := vm.DelegateCall(asyncIt, ReqNext, nil, UndefVal(), 0)
	if err != nil || !called || promVal.Tag != TagObj {
		t.Fatalf("DelegateCall(AsyncFromSync, next) = (%v, %v, %v)", promVal, called, err)
	}
	if resolvedVal.Tag != TagObj || vm.GetObj(resolvedVal.ID, vm.Names.Value).Num != 7 {
		t.Fatalf("expected resolved iter result value=7, got %+v", resolvedVal)
	}

	// AsyncClose invokes return() on adapted iterator and on custom async iterators.
	closeRes, closedCalled, err := vm.AsyncClose(asyncIt, 0)
	if err != nil || !closedCalled || closeRes.Tag != TagObj {
		t.Fatalf("AsyncClose(AsyncFromSync) = (%v, %v, %v)", closeRes, closedCalled, err)
	}
	if _, calledNil, err := vm.AsyncClose(NullVal(), 0); err != nil || calledNil {
		t.Fatalf("AsyncClose(null) = (%v, %v)", calledNil, err)
	}
}
