package iteration

import (
	"testing"

	pstr "github.com/aperturerobotics/isojs/strings"
	rt "github.com/aperturerobotics/isojs/vmrt"
)

func makeSeqIterator(vm *rt.VM, vals []rt.Value, useGetters bool, onReturn func() (rt.Value, *rt.Value)) rt.Value {
	// Build a custom JS iterator object yielding vals sequentially.
	idx := 0
	itID := vm.NewObject()
	nextFn := vm.NewNative(func(vm *rt.VM, _ rt.Value, _ []rt.Value) (rt.Value, *rt.Value) {
		resID := vm.NewObject()
		done := idx >= len(vals)
		var val rt.Value = rt.Undef()
		if !done {
			val = vals[idx]
			idx++
		}
		if useGetters {
			d := done
			v := val
			vm.DefineAccessor(resID, vm.Names.Done, vm.NewNative(func(*rt.VM, rt.Value, []rt.Value) (rt.Value, *rt.Value) {
				return rt.BoolVal(d), nil
			}), rt.Undef())
			vm.DefineAccessor(resID, vm.Names.Value, vm.NewNative(func(*rt.VM, rt.Value, []rt.Value) (rt.Value, *rt.Value) {
				return v, nil
			}), rt.Undef())
		} else {
			vm.Define(resID, vm.Names.Done, rt.BoolVal(done))
			vm.Define(resID, vm.Names.Value, val)
		}
		return rt.ObjVal(resID), nil
	})
	vm.Define(itID, vm.Names.Next, nextFn)
	if onReturn != nil {
		vm.Define(itID, vm.Names.Return, vm.NewNative(func(*rt.VM, rt.Value, []rt.Value) (rt.Value, *rt.Value) {
			return onReturn()
		}))
	}
	return rt.ObjVal(itID)
}

func TestStepsByCall(t *testing.T) {
	// Verify built-in fast paths vs custom iterators.
	vm := rt.NewVM()
	arrIt := rt.PackSlot(rt.ObjVal(vm.Alloc(rt.Obj{Kind: rt.KindArrayIter})))
	genIt := rt.PackSlot(rt.ObjVal(vm.Alloc(rt.Obj{Kind: rt.KindGenerator})))
	customIt := rt.PackSlot(rt.ObjVal(vm.NewObject()))
	fn := rt.PackSlot(vm.NewNative(nil))

	if StepsByCall(vm, arrIt, rt.PackSlot(rt.Undef())) {
		t.Fatal("built-in array iter with nullish next should not step by call")
	}
	if !StepsByCall(vm, arrIt, fn) {
		t.Fatal("built-in array iter with custom next must step by call")
	}
	if StepsByCall(vm, genIt, fn) {
		t.Fatal("generator should not step by call")
	}
	if !StepsByCall(vm, customIt, rt.PackSlot(rt.Undef())) {
		t.Fatal("custom object must step by call")
	}
}

func TestOpenNextStepAndRest(t *testing.T) {
	// Exercise OpOpen, OpStep (with exit jump), and OpRest via RunFrame.
	vm := rt.NewVM()
	vm.FuelAmt = 100
	// Push a dummy caller frame with 2 slots for the iterator record.
	vm.EnterNativeWith(0, 0, rt.Undef(), rt.Undef(), []rt.Value{rt.Undef(), rt.Undef()})

	iterable := vm.NewObject()
	it := makeSeqIterator(vm, []rt.Value{rt.NumVal(10), rt.NumVal(20), rt.NumVal(30)}, false, nil)
	iterFn := vm.NewNative(func(*rt.VM, rt.Value, []rt.Value) (rt.Value, *rt.Value) {
		return it, nil
	})
	vm.Define(iterable, pstr.SymIterator, iterFn)

	openFr := vm.EnterNativeWith(rt.NativeOpIteration, OpOpen, iterFn, rt.Undef(), []rt.Value{
		rt.Undef(), rt.Undef(), rt.NumVal(0), rt.NumVal(7), rt.ObjVal(iterable), rt.NumVal(0),
	})
	st, thrown := RunFrame(vm, OpOpen, openFr)
	if thrown != nil || st.Kind != rt.StepDoneEmpty {
		t.Fatalf("OpOpen failed: %+v (%v)", st, thrown)
	}
	if vm.FuelAmt != 93 {
		t.Fatalf("expected fuel 93, got %d", vm.FuelAmt)
	}
	storedIt := vm.Stack[0].Get()
	storedNext := vm.Stack[1].Get()

	// Step once with OpStep to receive 10.
	stepFr := vm.EnterNativeWith(rt.NativeOpIteration, OpStep, rt.Undef(), rt.Undef(), []rt.Value{
		storedIt, storedNext, rt.NumVal(0), rt.NumVal(99), rt.Undef(), rt.NumVal(0),
	})
	st, thrown = RunFrame(vm, OpStep, stepFr)
	if thrown != nil || st.Kind != rt.StepDone || st.Value.Num != 10 {
		t.Fatalf("OpStep #1 got %+v (%v)", st, thrown)
	}

	// Collect remaining [20, 30] with OpRest.
	outArr := vm.NewArray(nil)
	restFr := vm.EnterNativeWith(rt.NativeOpIteration, OpRest, rt.Undef(), rt.Undef(), []rt.Value{
		storedIt, storedNext, rt.NumVal(0), rt.NumVal(0), outArr, rt.NumVal(0),
	})
	st, thrown = RunFrame(vm, OpRest, restFr)
	if thrown != nil || st.Kind != rt.StepDone {
		t.Fatalf("OpRest failed: %+v (%v)", st, thrown)
	}
	items := vm.Heap[st.Value.ID].Items
	if len(items) != 2 || items[0].Num != 20 || items[1].Num != 30 {
		t.Fatalf("expected [20, 30], got %+v", items)
	}
	// Iterator slots must be cleared after completion.
	if vm.Stack[0].Get().Tag != rt.ValUndef {
		t.Fatal("expected caller iterator slot cleared on completion")
	}
}

func TestSpreadWithProgramGetters(t *testing.T) {
	// Exercise OpSpread with a getter [Symbol.iterator] and getter done/value results (nested OpResult).
	vm := rt.NewVM()
	iterable := vm.NewObject()
	it := makeSeqIterator(vm, []rt.Value{rt.NumVal(1), rt.NumVal(2)}, true, nil)
	vm.DefineAccessor(iterable, pstr.SymIterator, vm.NewNative(func(vm *rt.VM, _ rt.Value, _ []rt.Value) (rt.Value, *rt.Value) {
		return vm.NewNative(func(*rt.VM, rt.Value, []rt.Value) (rt.Value, *rt.Value) {
			return it, nil
		}), nil
	}), rt.Undef())

	outArr := vm.NewArray(nil)
	fr := vm.EnterNativeWith(rt.NativeOpIteration, OpSpread, rt.Undef(), rt.Undef(), []rt.Value{
		rt.ObjVal(iterable), rt.Undef(), rt.NumVal(0), rt.NumVal(0), outArr, rt.NumVal(flagReadingIter),
	})
	st, thrown := RunFrame(vm, OpSpread, fr)
	if thrown != nil || st.Kind != rt.StepDone {
		t.Fatalf("OpSpread failed: %+v (%v)", st, thrown)
	}
	items := vm.Heap[st.Value.ID].Items
	if len(items) != 2 || items[0].Num != 1 || items[1].Num != 2 {
		t.Fatalf("expected [1, 2], got %+v", items)
	}
}

func TestCloseQuietAndStrict(t *testing.T) {
	// Verify strict OpClose rejects non-object return() while quiet OpClose ignores it.
	vm := rt.NewVM()
	badIt := makeSeqIterator(vm, nil, false, func() (rt.Value, *rt.Value) {
		return rt.NumVal(123), nil
	})

	strictFr := vm.EnterNativeWith(rt.NativeOpIteration, OpClose, rt.Undef(), rt.Undef(), []rt.Value{
		badIt, rt.Undef(), rt.NumVal(0), rt.NumVal(0), rt.Undef(), rt.NumVal(0),
	})
	if _, thrown := RunFrame(vm, OpClose, strictFr); thrown == nil {
		t.Fatal("strict OpClose must throw when return() returns a primitive")
	}

	quietFr := vm.EnterNativeWith(rt.NativeOpIteration, OpClose, rt.Undef(), rt.Undef(), []rt.Value{
		badIt, rt.Undef(), rt.NumVal(0), rt.NumVal(1), rt.Undef(), rt.NumVal(0),
	})
	if st, thrown := RunFrame(vm, OpClose, quietFr); thrown != nil || st.Kind != rt.StepDoneEmpty {
		t.Fatalf("quiet OpClose should succeed silently, got %+v (%v)", st, thrown)
	}
}

func TestAdaptAsyncOpenCallResumeAndMethod(t *testing.T) {
	// Test OpAdapt settling promises (including getter results), OpAsyncOpen fallback, OpCall, OpResume, and OpMethod.
	vm := rt.NewVM()
	it := makeSeqIterator(vm, []rt.Value{rt.NumVal(77)}, true, nil)
	nextFn := vm.Peek(it.ID, vm.Names.Next)

	promID := vm.Alloc(rt.Obj{Kind: rt.KindPromise})
	adaptFr := vm.EnterNativeWith(rt.NativeOpIteration, OpAdapt, nextFn, rt.Undef(), []rt.Value{
		rt.ObjVal(promID), it, rt.NumVal(rt.ReqNext), rt.Undef(), rt.NumVal(0), rt.NumVal(ByUncounted),
	})
	st, thrown := RunFrame(vm, OpAdapt, adaptFr)
	if thrown != nil || st.Kind != rt.StepDone {
		t.Fatalf("OpAdapt failed: %+v (%v)", st, thrown)
	}
	if vm.Heap[promID].PromiseSt != 1 {
		t.Fatalf("expected fulfilled promise, got state %d", vm.Heap[promID].PromiseSt)
	}
	resObj := vm.Heap[promID].PromiseResult
	if v := vm.Peek(resObj.ID, vm.Names.Value); v.Num != 77 {
		t.Fatalf("expected adapted value 77, got %+v", v)
	}

	// OpAsyncOpen falls back from missing [Symbol.asyncIterator] to [Symbol.iterator].
	vm.EnterNativeWith(0, 0, rt.Undef(), rt.Undef(), []rt.Value{rt.Undef()})
	src := vm.NewObject()
	vm.Define(src, pstr.SymIterator, vm.NewNative(func(*rt.VM, rt.Value, []rt.Value) (rt.Value, *rt.Value) {
		return it, nil
	}))
	asyncFr := vm.EnterNativeWith(rt.NativeOpIteration, OpAsyncOpen, rt.Undef(), rt.Undef(), []rt.Value{
		rt.Undef(), rt.Undef(), rt.NumVal(0), rt.NumVal(0), rt.ObjVal(src), rt.NumVal(0),
	})
	st, thrown = RunFrame(vm, OpAsyncOpen, asyncFr)
	if thrown != nil || st.Value.ID != it.ID {
		t.Fatalf("OpAsyncOpen fallback failed: %+v (%v)", st, thrown)
	}

	// OpCall with argument.
	echo := vm.NewNative(func(_ *rt.VM, _ rt.Value, args []rt.Value) (rt.Value, *rt.Value) {
		return args[0], nil
	})
	callFr := vm.EnterNativeWith(rt.NativeOpIteration, OpCall, echo, rt.Undef(), []rt.Value{
		rt.NumVal(55), rt.NumVal(1),
	})
	st, thrown = RunFrame(vm, OpCall, callFr)
	if thrown != nil || st.Value.Num != 55 {
		t.Fatalf("OpCall failed: %+v (%v)", st, thrown)
	}

	// OpResume with generator callback.
	genID := vm.Alloc(rt.Obj{
		Kind: rt.KindGenerator,
		GenNextFn: func(_ *rt.VM, mode int, sent rt.Value) (rt.Value, bool, *rt.Value) {
			return sent, mode == rt.ReqReturn, nil
		},
	})
	resFr := vm.EnterNativeWith(rt.NativeOpIteration, OpResume, rt.Undef(), rt.Undef(), []rt.Value{
		rt.ObjVal(genID), rt.NumVal(rt.ReqReturn), rt.NumVal(88),
	})
	st, thrown = RunFrame(vm, OpResume, resFr)
	if thrown != nil || vm.Peek(st.Value.ID, vm.Names.Value).Num != 88 || !vm.Peek(st.Value.ID, vm.Names.Done).B {
		t.Fatalf("OpResume failed: %+v (%v)", st, thrown)
	}

	// OpMethod jumps to missing target when throw property is absent.
	mFr := vm.EnterNativeWith(rt.NativeOpIteration, OpMethod, rt.Undef(), rt.Undef(), []rt.Value{
		it, rt.NumVal(float64(vm.Names.Throw)), rt.Undef(), rt.NumVal(0),
		rt.NumVal(rt.ReqThrow), rt.NumVal(0), rt.NumVal(42), rt.NumVal(0),
	})
	st, thrown = RunFrame(vm, OpMethod, mFr)
	if thrown != nil || st.Kind != rt.StepJump || st.Target != 42 {
		t.Fatalf("OpMethod missing jump failed: %+v (%v)", st, thrown)
	}
}

// --- helpers ---------------------------------------------------------------

func errMsg(vm *rt.VM, v *rt.Value) string {
	if v == nil {
		return ""
	}
	if id, ok := v.AsObj(); ok {
		return vm.QuietString(vm.Peek(id, vm.Names.Message))
	}
	return vm.QuietString(*v)
}

func throwing(vm *rt.VM, msg string) rt.Value {
	return vm.NewNative(func(vm *rt.VM, _ rt.Value, _ []rt.Value) (rt.Value, *rt.Value) {
		e := vm.TypeError(msg)
		return rt.Undef(), &e
	})
}

func returning(vm *rt.VM, v rt.Value) rt.Value {
	return vm.NewNative(func(*rt.VM, rt.Value, []rt.Value) (rt.Value, *rt.Value) { return v, nil })
}

func getterOf(vm *rt.VM, v rt.Value) rt.Value { return returning(vm, v) }

// withCaller pushes a plain caller frame holding an iterator record (it, next).
func withCaller(vm *rt.VM) rt.Frame {
	return vm.EnterNativeWith(rt.NativeOpNone, 0, rt.Undef(), rt.Undef(), []rt.Value{vm.StringVal("it"), vm.StringVal("next")})
}

func run(vm *rt.VM, sub uint16, callee, this rt.Value, slots ...rt.Value) (rt.Step, *rt.Value) {
	fr := vm.EnterNativeWith(rt.NativeOpIteration, sub, callee, this, slots)
	return RunFrame(vm, sub, fr)
}

func iterResult(vm *rt.VM, value rt.Value, done bool) rt.Value {
	id := vm.NewObject()
	vm.Define(id, vm.Names.Value, value)
	vm.Define(id, vm.Names.Done, rt.BoolVal(done))
	return rt.ObjVal(id)
}

func iterWithNext(vm *rt.VM, next rt.Value) rt.Value {
	id := vm.NewObject()
	vm.Define(id, vm.Names.Next, next)
	return rt.ObjVal(id)
}

func iterableOf(vm *rt.VM, it rt.Value) rt.Value {
	id := vm.NewObject()
	vm.Define(id, pstr.SymIterator, returning(vm, it))
	return rt.ObjVal(id)
}

func nums(vm *rt.VM, v rt.Value) []float64 {
	var out []float64
	for _, item := range vm.Heap[v.ID].Items {
		out = append(out, item.Num)
	}
	return out
}

// --- decoding helpers ------------------------------------------------------

func TestStepsByCallKindsAndDecoders(t *testing.T) {
	vm := rt.NewVM()
	fn := rt.PackSlot(vm.NewNative(nil))
	undef := rt.PackSlot(rt.Undef())
	for _, k := range []rt.KindTag{rt.KindArrayIter, rt.KindMapIter, rt.KindStrIter, rt.KindListIter} {
		it := rt.PackSlot(rt.ObjVal(vm.Alloc(rt.Obj{Kind: k})))
		if StepsByCall(vm, it, undef) || StepsByCall(vm, it, rt.PackSlot(rt.Null())) {
			t.Fatalf("kind %d with nullish next must not step by call", k)
		}
		if !StepsByCall(vm, it, fn) {
			t.Fatalf("kind %d with a next must step by call", k)
		}
	}
	for _, k := range []rt.KindTag{rt.KindExoticIter, rt.KindIterHelper, rt.KindOrdinary} {
		if !StepsByCall(vm, rt.PackSlot(rt.ObjVal(vm.Alloc(rt.Obj{Kind: k}))), undef) {
			t.Fatalf("kind %d must step by call", k)
		}
	}
	if StepsByCall(vm, rt.PackSlot(rt.NumVal(1)), fn) || StepsByCall(vm, rt.PackSlot(rt.ObjVal(rt.ID(len(vm.Heap)+5))), fn) {
		t.Fatal("non-objects and unknown ids never step by call")
	}

	if v, ok := ItemOf(rt.PackSlot(rt.Uninit())); ok || v.Tag != rt.ValUndef {
		t.Fatal("ItemOf(uninit) must be done")
	}
	if v, ok := ItemOf(rt.PackSlot(rt.Undef())); !ok || v.Tag != rt.ValUndef {
		t.Fatal("ItemOf(undefined) is a yielded undefined")
	}
	if v, ok := ItemOf(rt.PackSlot(rt.NumVal(4))); !ok || v.Num != 4 {
		t.Fatal("ItemOf(4)")
	}

	if v, done := PartsOf(vm, rt.PackSlot(rt.NumVal(1))); !done || v.Tag != rt.ValUndef {
		t.Fatal("PartsOf(non-object)")
	}
	if _, done := PartsOf(vm, rt.PackSlot(vm.NewArray([]rt.Value{rt.NumVal(1)}))); !done {
		t.Fatal("PartsOf(short array)")
	}
	if _, done := PartsOf(vm, rt.PackSlot(rt.ObjVal(rt.ID(len(vm.Heap)+5)))); !done {
		t.Fatal("PartsOf(unknown id)")
	}
	if v, done := PartsOf(vm, rt.PackSlot(vm.NewArray([]rt.Value{rt.NumVal(3), rt.NumVal(0)}))); done || v.Num != 3 {
		t.Fatal("PartsOf([3, 0])")
	}
	if v, done := PartsOf(vm, rt.PackSlot(vm.NewArray([]rt.Value{rt.NumVal(5), vm.StringVal("y")}))); !done || v.Num != 5 {
		t.Fatal("PartsOf([5, 'y'])")
	}

	// Unknown sub-ops finish at once.
	if st, thrown := Step(vm, 99, rt.Frame{}, rt.Input{}); thrown != nil || st.Kind != rt.StepDone || st.Value.Tag != rt.ValUndef {
		t.Fatal("unknown sub-op")
	}
}

func TestReadResultAndReadParts(t *testing.T) {
	vm := rt.NewVM()
	catching := withCaller(vm)

	if _, _, thrown := ReadResult(vm, rt.PackSlot(rt.NumVal(1)), nil); errMsg(vm, thrown) != "Iterator next() result must be an object." {
		t.Fatalf("ReadResult(non-object) = %q", errMsg(vm, thrown))
	}
	item, pushed, thrown := ReadResult(vm, rt.PackSlot(iterResult(vm, rt.NumVal(1), true)), nil)
	if item != nil || pushed != nil || thrown != nil {
		t.Fatal("done result yields nothing")
	}
	empty := vm.NewObject()
	item, _, _ = ReadResult(vm, rt.PackSlot(rt.ObjVal(empty)), nil)
	if item == nil || item.Tag != rt.ValUndef {
		t.Fatal("a result without done yields its (undefined) value")
	}
	item, _, _ = ReadResult(vm, rt.PackSlot(iterResult(vm, rt.NumVal(8), false)), nil)
	if item == nil || item.Num != 8 {
		t.Fatal("plain result value")
	}

	// A getter on done or value pushes a RESULT frame and registers a handler on the catcher.
	frames := len(vm.Frames)
	withGetter := vm.NewObject()
	vm.DefineAccessor(withGetter, vm.Names.Value, getterOf(vm, rt.NumVal(1)), rt.Undef())
	item, pushed, thrown = ReadResult(vm, rt.PackSlot(rt.ObjVal(withGetter)), &catching)
	if item != nil || thrown != nil || pushed == nil || pushed.Kind != rt.StepPushed {
		t.Fatal("ReadResult with getter must push")
	}
	if len(vm.Frames) != frames+1 || vm.Frames[len(vm.Frames)-1].Sub != OpResult || vm.Entered {
		t.Fatal("RESULT frame not pushed")
	}
	if h := vm.Frames[catching.Idx].Handlers; len(h) != 1 || h[0].PC != rt.ThrewPC || h[0].SP != 2 {
		t.Fatalf("catching handler = %+v", h)
	}
	if got := vm.Frames[len(vm.Frames)-1]; vm.Stack[got.Base+resFor].Get().Num != forItem {
		t.Fatal("ReadResult must read for an item")
	}
	vm.PopFrame()
	// Without a catcher no handler is registered.
	_, pushed, _ = ReadResult(vm, rt.PackSlot(rt.ObjVal(withGetter)), nil)
	if pushed == nil || len(vm.Frames[catching.Idx].Handlers) != 1 {
		t.Fatal("ReadResult without a catcher")
	}
	vm.PopFrame()

	if _, thrown = ReadParts(vm, rt.NumVal(0), catching); errMsg(vm, thrown) != "Iterator result must be an object." {
		t.Fatal("ReadParts(non-object)")
	}
	if st, thrown := ReadParts(vm, iterResult(vm, rt.NumVal(1), false), catching); st != nil || thrown != nil {
		t.Fatal("ReadParts(plain) must not push")
	}
	doneGetter := vm.NewObject()
	vm.DefineAccessor(doneGetter, vm.Names.Done, getterOf(vm, rt.BoolVal(true)), rt.Undef())
	st, thrown := ReadParts(vm, rt.ObjVal(doneGetter), catching)
	if thrown != nil || st == nil || st.Kind != rt.StepPushed {
		t.Fatal("ReadParts(getter) must push")
	}
	top := vm.Frames[len(vm.Frames)-1]
	if top.Sub != OpResult || vm.Stack[top.Base+resFor].Get().Num != forParts || len(vm.Frames[catching.Idx].Handlers) != 2 {
		t.Fatal("ReadParts frame")
	}
	res, thrown := RunFrame(vm, OpResult, rt.Frame{Idx: len(vm.Frames) - 1})
	if thrown != nil {
		t.Fatal(errMsg(vm, thrown))
	}
	if v, done := PartsOf(vm, rt.PackSlot(res.Value)); !done || v.Tag != rt.ValUndef {
		t.Fatal("parts of done getter result")
	}
}

// --- opening ---------------------------------------------------------------

func TestOpenStepPaths(t *testing.T) {
	vm := rt.NewVM()
	caller := withCaller(vm)
	base := vm.Frames[caller.Idx].Base
	next := vm.NewNative(nil)
	it := iterWithNext(vm, next)

	// Opening by the frame's callee writes the record into the caller at slotTarget.
	vm.FuelAmt = 50
	method := returning(vm, it)
	st, thrown := run(vm, OpOpen, method, rt.Undef(), rt.Undef(), rt.Undef(), rt.NumVal(0), rt.NumVal(5), rt.ObjVal(vm.NewObject()), rt.NumVal(0))
	if thrown != nil || st.Kind != rt.StepDoneEmpty || vm.FuelAmt != 45 {
		t.Fatalf("open = %+v %q fuel=%d", st, errMsg(vm, thrown), vm.FuelAmt)
	}
	if vm.Stack[base].Get().ID != it.ID || vm.Stack[base+1].Get().ID != next.ID {
		t.Fatal("caller record not written")
	}

	// [Symbol.iterator] read through a getter (flagReadingIter).
	src := vm.NewObject()
	vm.DefineAccessor(src, pstr.SymIterator, getterOf(vm, returning(vm, it)), rt.Undef())
	st, thrown = run(vm, OpOpen, rt.Undef(), rt.Undef(), rt.Undef(), rt.Undef(), rt.NumVal(0), rt.NumVal(0), rt.ObjVal(src), rt.NumVal(flagReadingIter))
	if thrown != nil || st.Kind != rt.StepDoneEmpty {
		t.Fatalf("getter open: %q", errMsg(vm, thrown))
	}
	// A data [Symbol.iterator] with the flag set.
	st, thrown = run(vm, OpOpen, rt.Undef(), rt.Undef(), rt.Undef(), rt.Undef(), rt.NumVal(0), rt.NumVal(0), iterableOf(vm, it), rt.NumVal(flagReadingIter))
	if thrown != nil || st.Kind != rt.StepDoneEmpty {
		t.Fatalf("data open: %q", errMsg(vm, thrown))
	}

	// next read through a getter (flagReadingMethod).
	nextGetter := vm.NewObject()
	vm.DefineAccessor(nextGetter, vm.Names.Next, getterOf(vm, next), rt.Undef())
	vm.Stack[base] = rt.PackSlot(rt.Undef())
	if _, thrown = run(vm, OpOpen, returning(vm, rt.ObjVal(nextGetter)), rt.Undef(), rt.Undef(), rt.Undef(), rt.NumVal(0), rt.NumVal(0), rt.Null(), rt.NumVal(0)); thrown != nil {
		t.Fatalf("next getter open: %q", errMsg(vm, thrown))
	}
	if vm.Stack[base].Get().ID != nextGetter {
		t.Fatal("record must hold the iterator whose next was a getter")
	}

	badGetter := vm.NewObject()
	vm.DefineAccessor(badGetter, pstr.SymIterator, rt.NumVal(1), rt.Undef())
	badNextGetter := vm.NewObject()
	vm.DefineAccessor(badNextGetter, vm.Names.Next, rt.NumVal(1), rt.Undef())
	nonCallable := vm.NewObject()
	vm.Define(nonCallable, pstr.SymIterator, rt.NumVal(3))
	failures := []struct {
		name   string
		callee rt.Value
		src    rt.Value
		flag   int
		want   string
	}{
		{"primitive source", rt.Undef(), rt.NumVal(1), flagReadingIter, "Value is not iterable."},
		{"non-callable getter", rt.Undef(), rt.ObjVal(badGetter), flagReadingIter, "Getter must be a function."},
		{"non-callable method", rt.Undef(), rt.ObjVal(nonCallable), flagReadingIter, "Iterator method must be a function."},
		{"missing method", rt.Undef(), rt.ObjVal(vm.NewObject()), flagReadingIter, "Iterator method must be a function."},
		{"primitive iterator", returning(vm, rt.NumVal(1)), rt.Undef(), 0, "Iterator method result must be an object."},
		{"missing next", returning(vm, rt.ObjVal(vm.NewObject())), rt.Undef(), 0, "Iterator next must be a function."},
		{"non-callable next getter", returning(vm, rt.ObjVal(badNextGetter)), rt.Undef(), 0, "Getter must be a function."},
		{"next getter returns non-callable", returning(vm, func() rt.Value {
			o := vm.NewObject()
			vm.DefineAccessor(o, vm.Names.Next, getterOf(vm, rt.NumVal(2)), rt.Undef())
			return rt.ObjVal(o)
		}()), rt.Undef(), 0, "Iterator next must be a function."},
		{"method throws", throwing(vm, "open failed"), rt.Undef(), 0, "open failed"},
	}
	for _, f := range failures {
		_, thrown := run(vm, OpOpen, f.callee, rt.Undef(), rt.Undef(), rt.Undef(), rt.NumVal(0), rt.NumVal(0), f.src, rt.NumVal(float64(f.flag)))
		if errMsg(vm, thrown) != f.want {
			t.Errorf("%s: got %q, want %q", f.name, errMsg(vm, thrown), f.want)
		}
	}
	if len(vm.Frames) != 1 {
		t.Fatalf("frames leaked: %d", len(vm.Frames))
	}

	fr := vm.EnterNativeWith(rt.NativeOpIteration, OpOpen, rt.Undef(), rt.Undef(), make([]rt.Value, 6))
	if st, _ := Step(vm, OpOpen, fr, rt.Input{Kind: rt.InputKind(9)}); st.Kind != rt.StepDoneEmpty {
		t.Fatal("unknown input")
	}
}

// --- stepping --------------------------------------------------------------

func TestNextStepModes(t *testing.T) {
	vm := rt.NewVM()
	caller := withCaller(vm)
	base := vm.Frames[caller.Idx].Base
	reset := func() {
		vm.Stack[base] = rt.PackSlot(vm.StringVal("it"))
		vm.Stack[base+1] = rt.PackSlot(vm.StringVal("next"))
	}
	cleared := func() bool {
		return vm.Stack[base].Get().Tag == rt.ValUndef && vm.Stack[base+1].Get().Tag == rt.ValUndef
	}

	it := makeSeqIterator(vm, []rt.Value{rt.NumVal(1), rt.NumVal(2)}, false, nil)
	next := vm.Peek(it.ID, vm.Names.Next)

	st, thrown := run(vm, OpNext, rt.Undef(), rt.Undef(), it, next, rt.NumVal(0), rt.NumVal(0), rt.Undef(), rt.NumVal(0))
	if thrown != nil || st.Kind != rt.StepDone || st.Value.Num != 1 || cleared() {
		t.Fatal("OpNext first value")
	}
	// A nullish next is read from the iterator.
	st, _ = run(vm, OpNext, rt.Undef(), rt.Undef(), it, rt.Undef(), rt.NumVal(0), rt.NumVal(0), rt.Undef(), rt.NumVal(0))
	if st.Value.Num != 2 {
		t.Fatal("OpNext direct next")
	}
	st, _ = run(vm, OpNext, rt.Undef(), rt.Undef(), it, next, rt.NumVal(0), rt.NumVal(0), rt.Undef(), rt.NumVal(0))
	if st.Kind != rt.StepDone || st.Value.Tag != rt.ValUndef || !cleared() {
		t.Fatal("OpNext done must clear the record and return undefined")
	}
	reset()
	st, _ = run(vm, OpStep, rt.Undef(), rt.Undef(), it, next, rt.NumVal(0), rt.NumVal(31), rt.Undef(), rt.NumVal(0))
	if st.Kind != rt.StepJump || st.Target != 31 || !cleared() {
		t.Fatal("OpStep done must jump to its exit")
	}

	// next read through a getter (flagReadingNext).
	getterIt := vm.NewObject()
	vm.DefineAccessor(getterIt, vm.Names.Next, getterOf(vm, next), rt.Undef())
	it2 := makeSeqIterator(vm, []rt.Value{rt.NumVal(5)}, false, nil)
	vm.Heap[getterIt].Props[0].Getter = getterOf(vm, vm.Peek(it2.ID, vm.Names.Next))
	st, thrown = run(vm, OpNext, rt.Undef(), rt.Undef(), rt.ObjVal(getterIt), rt.Undef(), rt.NumVal(0), rt.NumVal(0), rt.Undef(), rt.NumVal(0))
	if thrown != nil || st.Value.Num != 5 {
		t.Fatalf("next getter: %+v %q", st, errMsg(vm, thrown))
	}
	badNext := vm.NewObject()
	vm.DefineAccessor(badNext, vm.Names.Next, rt.NumVal(1), rt.Undef())
	if _, thrown = run(vm, OpNext, rt.Undef(), rt.Undef(), rt.ObjVal(badNext), rt.Undef(), rt.NumVal(0), rt.NumVal(0), rt.Undef(), rt.NumVal(0)); errMsg(vm, thrown) != "Getter must be a function." {
		t.Fatal("non-callable next getter")
	}

	// Getter results go through a RESULT frame, for OpStep and OpRest.
	gIt := makeSeqIterator(vm, []rt.Value{rt.NumVal(7), rt.NumVal(8), rt.NumVal(9)}, true, nil)
	gNext := vm.Peek(gIt.ID, vm.Names.Next)
	st, thrown = run(vm, OpStep, rt.Undef(), rt.Undef(), gIt, gNext, rt.NumVal(0), rt.NumVal(3), rt.Undef(), rt.NumVal(0))
	if thrown != nil || st.Kind != rt.StepDone || st.Value.Num != 7 {
		t.Fatalf("OpStep getter = %+v %q", st, errMsg(vm, thrown))
	}
	reset()
	out := vm.NewArray(nil)
	st, thrown = run(vm, OpRest, rt.Undef(), rt.Undef(), gIt, gNext, rt.NumVal(0), rt.NumVal(0), out, rt.NumVal(0))
	if thrown != nil || st.Value.ID != out.ID || len(nums(vm, out)) != 2 || nums(vm, out)[1] != 9 || !cleared() {
		t.Fatalf("OpRest getter = %v", nums(vm, out))
	}
	reset()
	st, _ = run(vm, OpStep, rt.Undef(), rt.Undef(), gIt, gNext, rt.NumVal(0), rt.NumVal(12), rt.Undef(), rt.NumVal(0))
	if st.Kind != rt.StepJump || st.Target != 12 {
		t.Fatal("OpStep getter done")
	}
	// OpRest into a non-array target just finishes.
	reset()
	st, _ = run(vm, OpRest, rt.Undef(), rt.Undef(), makeSeqIterator(vm, []rt.Value{rt.NumVal(1)}, false, nil), rt.Undef(), rt.NumVal(0), rt.NumVal(0), rt.Undef(), rt.NumVal(0))
	if st.Kind != rt.StepDone || st.Value.Tag != rt.ValUndef {
		t.Fatal("OpRest without array")
	}

	// Failures forget the iterator so it is not closed.
	reset()
	primNext := returning(vm, rt.NumVal(1))
	if _, thrown = run(vm, OpNext, rt.Undef(), rt.Undef(), iterWithNext(vm, primNext), primNext, rt.NumVal(0), rt.NumVal(0), rt.Undef(), rt.NumVal(0)); errMsg(vm, thrown) != "Iterator next() result must be an object." || !cleared() {
		t.Fatal("primitive result must throw and clear")
	}
	reset()
	boom := throwing(vm, "next failed")
	if _, thrown = run(vm, OpStep, rt.Undef(), rt.Undef(), iterWithNext(vm, boom), boom, rt.NumVal(0), rt.NumVal(0), rt.Undef(), rt.NumVal(0)); errMsg(vm, thrown) != "next failed" || !cleared() {
		t.Fatal("throwing next must propagate and clear")
	}
	reset()
	failingResult := vm.NewObject()
	vm.DefineAccessor(failingResult, vm.Names.Done, throwing(vm, "done failed"), rt.Undef())
	failNext := returning(vm, rt.ObjVal(failingResult))
	if _, thrown = run(vm, OpNext, rt.Undef(), rt.Undef(), iterWithNext(vm, failNext), failNext, rt.NumVal(0), rt.NumVal(0), rt.Undef(), rt.NumVal(0)); errMsg(vm, thrown) != "done failed" || !cleared() {
		t.Fatal("throwing done getter must propagate and clear")
	}
	if len(vm.Frames) != 1 {
		t.Fatalf("frames leaked: %d", len(vm.Frames))
	}

	fr := vm.EnterNativeWith(rt.NativeOpIteration, OpNext, rt.Undef(), rt.Undef(), make([]rt.Value, 6))
	if st, _ := Step(vm, OpNext, fr, rt.Input{Kind: rt.InputKind(9)}); st.Kind != rt.StepDoneEmpty {
		t.Fatal("unknown input")
	}
}

func TestCallNextCallKinds(t *testing.T) {
	vm := rt.NewVM()
	next := vm.NewNative(nil)
	kindFor := func(k rt.KindTag, nextSlot rt.Value) rt.StepKind {
		id := vm.Alloc(rt.Obj{Kind: k})
		vm.Define(id, vm.Names.Next, next)
		fr := vm.EnterNativeWith(rt.NativeOpIteration, OpNext, rt.Undef(), rt.Undef(), []rt.Value{rt.ObjVal(id), nextSlot, rt.NumVal(0), rt.NumVal(0), rt.Undef(), rt.NumVal(0)})
		st, thrown := Step(vm, OpNext, fr, rt.Input{Kind: rt.InputStart})
		if thrown != nil {
			t.Fatal(errMsg(vm, thrown))
		}
		if h := vm.Frames[fr.Idx].Handlers; len(h) != 1 || h[0].PC != rt.ThrewPC || h[0].SP != 6 {
			t.Fatalf("handler = %+v", h)
		}
		if st.This.Get().ID != id || st.Callee.Get().ID != next.ID || len(st.Args) != 0 {
			t.Fatal("call target")
		}
		vm.PopFrame()
		return st.Kind
	}
	if kindFor(rt.KindOrdinary, next) != rt.StepCall || kindFor(rt.KindOrdinary, rt.Undef()) != rt.StepCall {
		t.Fatal("ordinary iterators count their calls")
	}
	if kindFor(rt.KindIterHelper, next) != rt.StepCallUncounted || kindFor(rt.KindIterHelper, rt.Undef()) != rt.StepCallUncounted {
		t.Fatal("iterator helpers never count")
	}
	if kindFor(rt.KindExoticIter, next) != rt.StepCall {
		t.Fatal("exotic iterators with a cached next count")
	}
	if kindFor(rt.KindExoticIter, rt.Undef()) != rt.StepCallUncounted {
		t.Fatal("exotic iterators read directly do not count")
	}
}

// --- spreading -------------------------------------------------------------

func TestSpreadStepPaths(t *testing.T) {
	vm := rt.NewVM()
	spread := func(callee rt.Value, src rt.Value, flag int) (rt.Value, *rt.Value) {
		out := vm.NewArray(nil)
		st, thrown := run(vm, OpSpread, callee, rt.Undef(), src, rt.Undef(), rt.NumVal(0), rt.NumVal(0), out, rt.NumVal(float64(flag)))
		if thrown == nil && (st.Kind != rt.StepDone || st.Value.ID != out.ID) {
			t.Fatalf("spread must finish with its output, got %+v", st)
		}
		return out, thrown
	}

	// Opening by the frame's callee.
	it := makeSeqIterator(vm, []rt.Value{rt.NumVal(1), rt.NumVal(2), rt.NumVal(3)}, false, nil)
	out, thrown := spread(returning(vm, it), rt.ObjVal(vm.NewObject()), 0)
	if thrown != nil || len(nums(vm, out)) != 3 || nums(vm, out)[2] != 3 {
		t.Fatalf("spread by callee = %v %q", nums(vm, out), errMsg(vm, thrown))
	}
	// A data [Symbol.iterator] with getter-read results.
	out, thrown = spread(rt.Undef(), iterableOf(vm, makeSeqIterator(vm, []rt.Value{rt.NumVal(4)}, true, nil)), flagReadingIter)
	if thrown != nil || len(nums(vm, out)) != 1 || nums(vm, out)[0] != 4 {
		t.Fatal("spread with getter results")
	}
	// next read through a getter.
	inner := makeSeqIterator(vm, []rt.Value{rt.NumVal(6)}, false, nil)
	viaGetter := vm.NewObject()
	vm.DefineAccessor(viaGetter, vm.Names.Next, getterOf(vm, vm.Peek(inner.ID, vm.Names.Next)), rt.Undef())
	out, thrown = spread(returning(vm, rt.ObjVal(viaGetter)), rt.Undef(), 0)
	if thrown != nil || len(nums(vm, out)) != 1 || nums(vm, out)[0] != 6 {
		t.Fatalf("spread next getter %q", errMsg(vm, thrown))
	}
	// An empty iterator spreads nothing.
	out, thrown = spread(returning(vm, makeSeqIterator(vm, nil, false, nil)), rt.Undef(), 0)
	if thrown != nil || len(vm.Heap[out.ID].Items) != 0 {
		t.Fatal("empty spread")
	}

	badIterGetter := vm.NewObject()
	vm.DefineAccessor(badIterGetter, pstr.SymIterator, rt.NumVal(0), rt.Undef())
	getterNonCallable := vm.NewObject()
	vm.DefineAccessor(getterNonCallable, pstr.SymIterator, getterOf(vm, rt.NumVal(0)), rt.Undef())
	badNextGetter := vm.NewObject()
	vm.DefineAccessor(badNextGetter, vm.Names.Next, rt.NumVal(0), rt.Undef())
	nextGetterNonCallable := vm.NewObject()
	vm.DefineAccessor(nextGetterNonCallable, vm.Names.Next, getterOf(vm, rt.Null()), rt.Undef())
	primNext := returning(vm, rt.NumVal(1))
	cases := []struct {
		name   string
		callee rt.Value
		src    rt.Value
		flag   int
		want   string
	}{
		{"primitive source", rt.Undef(), vm.StringVal("abc"), flagReadingIter, "Value is not iterable."},
		{"non-callable getter", rt.Undef(), rt.ObjVal(badIterGetter), flagReadingIter, "Getter must be a function."},
		{"getter returns non-callable", rt.Undef(), rt.ObjVal(getterNonCallable), flagReadingIter, "Iterator method must be a function."},
		{"primitive iterator", returning(vm, rt.Null()), rt.Undef(), 0, "Iterator method result must be an object."},
		{"missing next", returning(vm, rt.ObjVal(vm.NewObject())), rt.Undef(), 0, "Iterator next must be a function."},
		{"non-callable next getter", returning(vm, rt.ObjVal(badNextGetter)), rt.Undef(), 0, "Getter must be a function."},
		{"next getter returns non-callable", returning(vm, rt.ObjVal(nextGetterNonCallable)), rt.Undef(), 0, "Iterator next must be a function."},
		{"primitive result", returning(vm, iterWithNext(vm, primNext)), rt.Undef(), 0, "Iterator next() result must be an object."},
		{"throwing next", returning(vm, iterWithNext(vm, throwing(vm, "spread next"))), rt.Undef(), 0, "spread next"},
		{"throwing method", throwing(vm, "spread open"), rt.Undef(), 0, "spread open"},
	}
	for _, c := range cases {
		if _, thrown := spread(c.callee, c.src, c.flag); errMsg(vm, thrown) != c.want {
			t.Errorf("%s: got %q, want %q", c.name, errMsg(vm, thrown), c.want)
		}
	}
	if len(vm.Frames) != 0 {
		t.Fatalf("frames leaked: %d", len(vm.Frames))
	}

	// Spreading into a non-array target keeps going until done.
	st, thrown := run(vm, OpSpread, returning(vm, makeSeqIterator(vm, []rt.Value{rt.NumVal(1)}, false, nil)), rt.Undef(), rt.Undef(), rt.Undef(), rt.NumVal(0), rt.NumVal(0), rt.Undef(), rt.NumVal(0))
	if thrown != nil || st.Kind != rt.StepDone || st.Value.Tag != rt.ValUndef {
		t.Fatal("spread without an array")
	}
	fr := vm.EnterNativeWith(rt.NativeOpIteration, OpSpread, rt.Undef(), rt.Undef(), make([]rt.Value, 6))
	if st, _ := Step(vm, OpSpread, fr, rt.Input{Kind: rt.InputKind(9)}); st.Kind != rt.StepDoneEmpty {
		t.Fatal("unknown input")
	}
}

// --- closing ---------------------------------------------------------------

func TestCloseStepPaths(t *testing.T) {
	vm := rt.NewVM()
	closeIt := func(it rt.Value, quiet bool) (rt.Step, *rt.Value) {
		q := 0.0
		if quiet {
			q = 1
		}
		return run(vm, OpClose, rt.Undef(), rt.Undef(), it, rt.Undef(), rt.NumVal(0), rt.NumVal(q), rt.Undef(), rt.NumVal(0))
	}
	withReturn := func(ret rt.Value) rt.Value {
		id := vm.NewObject()
		vm.Define(id, vm.Names.Return, ret)
		return rt.ObjVal(id)
	}
	withReturnGetter := func(getter rt.Value) rt.Value {
		id := vm.NewObject()
		vm.DefineAccessor(id, vm.Names.Return, getter, rt.Undef())
		return rt.ObjVal(id)
	}

	var calledWith rt.Value
	ret := vm.NewNative(func(vm *rt.VM, this rt.Value, _ []rt.Value) (rt.Value, *rt.Value) {
		calledWith = this
		return rt.ObjVal(vm.NewObject()), nil
	})
	ok := withReturn(ret)
	for _, quiet := range []bool{false, true} {
		calledWith = rt.Undef()
		if st, thrown := closeIt(ok, quiet); thrown != nil || st.Kind != rt.StepDoneEmpty || calledWith.ID != ok.ID {
			t.Fatalf("close (quiet=%v) with object result", quiet)
		}
		calledWith = rt.Undef()
		if st, thrown := closeIt(withReturnGetter(getterOf(vm, ret)), quiet); thrown != nil || st.Kind != rt.StepDoneEmpty || calledWith.Tag != rt.ValObj {
			t.Fatalf("close (quiet=%v) through a return getter", quiet)
		}
		// Nothing to close.
		for _, it := range []rt.Value{rt.Undef(), rt.NumVal(1), rt.ObjVal(vm.NewObject()), withReturn(rt.Null()), withReturnGetter(getterOf(vm, rt.Undef()))} {
			if st, thrown := closeIt(it, quiet); thrown != nil || st.Kind != rt.StepDoneEmpty {
				t.Fatalf("close (quiet=%v) of %+v", quiet, it)
			}
		}
	}

	strictFailures := []struct {
		name string
		it   rt.Value
		want string
	}{
		{"non-callable return", withReturn(rt.NumVal(1)), "Iterator return must be a function."},
		{"getter returns non-callable", withReturnGetter(getterOf(vm, rt.BoolVal(true))), "Iterator return must be a function."},
		{"non-callable getter", withReturnGetter(rt.NumVal(1)), "Getter must be a function."},
		{"throwing getter", withReturnGetter(throwing(vm, "getter boom")), "getter boom"},
		{"throwing return", withReturn(throwing(vm, "return boom")), "return boom"},
		{"primitive result", withReturn(returning(vm, rt.NumVal(1))), "Iterator return() result must be an object."},
		{"undefined result", withReturn(returning(vm, rt.Undef())), "Iterator return() result must be an object."},
	}
	for _, f := range strictFailures {
		if _, thrown := closeIt(f.it, false); errMsg(vm, thrown) != f.want {
			t.Errorf("strict %s: got %q, want %q", f.name, errMsg(vm, thrown), f.want)
		}
		if st, thrown := closeIt(f.it, true); thrown != nil || st.Kind != rt.StepDoneEmpty {
			t.Errorf("quiet %s must be ignored, got %q", f.name, errMsg(vm, thrown))
		}
	}

	// A generator's return result is not checked.
	gen := vm.Alloc(rt.Obj{Kind: rt.KindGenerator})
	vm.Define(gen, vm.Names.Return, returning(vm, rt.NumVal(1)))
	if st, thrown := closeIt(rt.ObjVal(gen), false); thrown != nil || st.Kind != rt.StepDoneEmpty {
		t.Fatalf("generator close: %q", errMsg(vm, thrown))
	}

	// The return call is always guarded by a handler.
	fr := vm.EnterNativeWith(rt.NativeOpIteration, OpClose, rt.Undef(), rt.Undef(), []rt.Value{ok, rt.Undef(), rt.NumVal(0), rt.NumVal(0), rt.Undef(), rt.NumVal(0)})
	st, _ := Step(vm, OpClose, fr, rt.Input{Kind: rt.InputStart})
	if st.Kind != rt.StepCallUncounted || st.This.Get().ID != ok.ID || len(vm.Frames[fr.Idx].Handlers) != 1 {
		t.Fatalf("close call step = %+v handlers=%d", st, len(vm.Frames[fr.Idx].Handlers))
	}
	if st, _ := Step(vm, OpClose, fr, rt.Input{Kind: rt.InputKind(9)}); st.Kind != rt.StepDoneEmpty {
		t.Fatal("unknown input")
	}
	vm.PopFrame()
	if len(vm.Frames) != 0 {
		t.Fatalf("frames leaked: %d", len(vm.Frames))
	}
}

// --- delegated calls and resumes -------------------------------------------

func TestCallAndResumeSteps(t *testing.T) {
	vm := rt.NewVM()
	var gotThis rt.Value
	var gotArgs int
	fn := vm.NewNative(func(vm *rt.VM, this rt.Value, args []rt.Value) (rt.Value, *rt.Value) {
		gotThis, gotArgs = this, len(args)
		return rt.NumVal(float64(len(args))), nil
	})
	recv := rt.ObjVal(vm.NewObject())
	st, thrown := run(vm, OpCall, fn, recv, rt.NumVal(5), rt.NumVal(0))
	if thrown != nil || st.Kind != rt.StepDone || st.Value.Num != 0 || gotArgs != 0 || gotThis.ID != recv.ID {
		t.Fatal("OpCall without argument")
	}
	if _, thrown = run(vm, OpCall, throwing(vm, "call boom"), rt.Undef(), rt.Undef(), rt.NumVal(1)); errMsg(vm, thrown) != "call boom" {
		t.Fatal("OpCall throwing")
	}
	fr := vm.EnterNativeWith(rt.NativeOpIteration, OpCall, fn, rt.Undef(), make([]rt.Value, 2))
	if st, _ := Step(vm, OpCall, fr, rt.Input{Kind: rt.InputKind(9)}); st.Kind != rt.StepDone || st.Value.Tag != rt.ValUndef {
		t.Fatal("unknown input")
	}
	vm.PopFrame()

	// Resume: no generator function, a failing one, and one yielding.
	if st, thrown = run(vm, OpResume, rt.Undef(), rt.Undef(), rt.NumVal(1), rt.NumVal(0), rt.Undef()); thrown != nil || st.Value.Tag != rt.ValUndef {
		t.Fatal("resume of a non-object")
	}
	plainGen := vm.Alloc(rt.Obj{Kind: rt.KindGenerator})
	if st, thrown = run(vm, OpResume, rt.Undef(), rt.Undef(), rt.ObjVal(plainGen), rt.NumVal(0), rt.Undef()); thrown != nil || st.Value.Tag != rt.ValUndef {
		t.Fatal("resume without GenNextFn")
	}
	failGen := vm.Alloc(rt.Obj{Kind: rt.KindGenerator, GenNextFn: func(vm *rt.VM, _ int, _ rt.Value) (rt.Value, bool, *rt.Value) {
		e := vm.TypeError("gen boom")
		return rt.Undef(), false, &e
	}})
	if _, thrown = run(vm, OpResume, rt.Undef(), rt.Undef(), rt.ObjVal(failGen), rt.NumVal(rt.ReqThrow), rt.Undef()); errMsg(vm, thrown) != "gen boom" {
		t.Fatal("resume throwing")
	}
	var gotMode int
	yieldGen := vm.Alloc(rt.Obj{Kind: rt.KindGenerator, GenNextFn: func(_ *rt.VM, mode int, sent rt.Value) (rt.Value, bool, *rt.Value) {
		gotMode = mode
		return sent, false, nil
	}})
	st, _ = run(vm, OpResume, rt.Undef(), rt.Undef(), rt.ObjVal(yieldGen), rt.NumVal(rt.ReqThrow), rt.NumVal(3))
	if gotMode != rt.ReqThrow || vm.Peek(st.Value.ID, vm.Names.Value).Num != 3 || vm.Peek(st.Value.ID, vm.Names.Done).B {
		t.Fatal("resume yielding")
	}
	fr = vm.EnterNativeWith(rt.NativeOpIteration, OpResume, rt.Undef(), rt.Undef(), []rt.Value{rt.ObjVal(yieldGen), rt.NumVal(0), rt.Undef()})
	e := vm.TypeError("delivered")
	if _, thrown = Step(vm, OpResume, fr, rt.Input{Kind: rt.InputThrew, Error: e}); errMsg(vm, thrown) != "delivered" {
		t.Fatal("resume threw input")
	}
	vm.PopFrame()
}

// --- async-from-sync adapter -----------------------------------------------

func TestAdaptStepPaths(t *testing.T) {
	vm := rt.NewVM()
	adapt := func(callee, sync rt.Value, how int, arg *rt.Value) (rt.ID, rt.Step, *rt.Value) {
		prom := vm.Alloc(rt.Obj{Kind: rt.KindPromise})
		a, has := rt.Undef(), 0.0
		if arg != nil {
			a, has = *arg, 1
		}
		st, thrown := run(vm, OpAdapt, callee, rt.Undef(), rt.ObjVal(prom), sync, rt.NumVal(rt.ReqNext), a, rt.NumVal(has), rt.NumVal(float64(how)))
		return prom, st, thrown
	}
	result := func(prom rt.ID) (float64, bool) {
		r := vm.Heap[prom].PromiseResult
		return vm.Peek(r.ID, vm.Names.Value).Num, vm.Peek(r.ID, vm.Names.Done).B
	}

	// Plain results fulfill with a fresh {value, done}.
	var gotArgs []rt.Value
	next := vm.NewNative(func(vm *rt.VM, _ rt.Value, args []rt.Value) (rt.Value, *rt.Value) {
		gotArgs = args
		return iterResult(vm, rt.NumVal(4), true), nil
	})
	arg := rt.NumVal(9)
	prom, st, thrown := adapt(next, rt.ObjVal(vm.NewObject()), ByUncounted, &arg)
	if thrown != nil || st.Kind != rt.StepDone || st.Value.ID != prom || vm.Heap[prom].PromiseSt != 1 {
		t.Fatal("adapt plain")
	}
	if v, done := result(prom); v != 4 || !done || len(gotArgs) != 1 || gotArgs[0].Num != 9 {
		t.Fatalf("adapt plain result %v %v args=%d", v, done, len(gotArgs))
	}
	prom, _, _ = adapt(next, rt.Undef(), ByCounted, nil)
	if vm.Heap[prom].PromiseSt != 1 || len(gotArgs) != 0 {
		t.Fatal("adapt counted without argument")
	}

	// The first step's call kind follows the mode, guarded by a handler.
	for how, want := range map[int]rt.StepKind{ByUncounted: rt.StepCallUncounted, ByCounted: rt.StepCall, ByClose: rt.StepCallUncounted} {
		p := vm.Alloc(rt.Obj{Kind: rt.KindPromise})
		fr := vm.EnterNativeWith(rt.NativeOpIteration, OpAdapt, next, rt.Undef(), []rt.Value{rt.ObjVal(p), rt.Undef(), rt.NumVal(0), rt.Undef(), rt.NumVal(0), rt.NumVal(float64(how))})
		st, _ := Step(vm, OpAdapt, fr, rt.Input{Kind: rt.InputStart})
		if st.Kind != want || len(vm.Frames[fr.Idx].Handlers) != 1 {
			t.Fatalf("how=%d kind=%d handlers=%d", how, st.Kind, len(vm.Frames[fr.Idx].Handlers))
		}
		if st, _ := Step(vm, OpAdapt, fr, rt.Input{Kind: rt.InputKind(9)}); st.Kind != rt.StepDone || st.Value.ID != p {
			t.Fatal("unknown input")
		}
		vm.PopFrame()
	}

	// Rejections: a throwing step, a primitive result, and a throwing getter.
	prom, _, thrown = adapt(throwing(vm, "sync boom"), rt.Undef(), ByUncounted, nil)
	if thrown != nil || vm.Heap[prom].PromiseSt != 2 || errMsg(vm, &vm.Heap[prom].PromiseResult) != "sync boom" {
		t.Fatal("adapt throwing step must reject")
	}
	prom, _, _ = adapt(returning(vm, rt.NumVal(1)), rt.Undef(), ByUncounted, nil)
	if vm.Heap[prom].PromiseSt != 2 || errMsg(vm, &vm.Heap[prom].PromiseResult) != "Iterator result must be an object." {
		t.Fatal("adapt primitive result must reject")
	}

	// Getter results go through a RESULT frame in parts mode.
	gIt := makeSeqIterator(vm, []rt.Value{rt.NumVal(11)}, true, nil)
	prom, _, thrown = adapt(vm.Peek(gIt.ID, vm.Names.Next), gIt, ByUncounted, nil)
	if v, done := result(prom); thrown != nil || vm.Heap[prom].PromiseSt != 1 || v != 11 || done {
		t.Fatalf("adapt getter result %v %v", v, done)
	}
	prom, _, _ = adapt(vm.Peek(gIt.ID, vm.Names.Next), gIt, ByUncounted, nil)
	if _, done := result(prom); !done {
		t.Fatal("adapt getter done")
	}
	bad := vm.NewObject()
	vm.DefineAccessor(bad, vm.Names.Value, throwing(vm, "value boom"), rt.Undef())
	prom, _, _ = adapt(returning(vm, rt.ObjVal(bad)), rt.Undef(), ByUncounted, nil)
	if vm.Heap[prom].PromiseSt != 2 || errMsg(vm, &vm.Heap[prom].PromiseResult) != "value boom" {
		t.Fatalf("adapt throwing getter must reject: %q", errMsg(vm, &vm.Heap[prom].PromiseResult))
	}

	// Closing after a missing throw always rejects.
	prom, _, _ = adapt(returning(vm, rt.ObjVal(vm.NewObject())), rt.Undef(), ByClose, nil)
	if vm.Heap[prom].PromiseSt != 2 || errMsg(vm, &vm.Heap[prom].PromiseResult) != "The delegated iterator does not provide a throw() method." {
		t.Fatalf("adapt close = %q", errMsg(vm, &vm.Heap[prom].PromiseResult))
	}
	prom, _, _ = adapt(returning(vm, rt.NumVal(0)), rt.Undef(), ByClose, nil)
	if vm.Heap[prom].PromiseSt != 2 || errMsg(vm, &vm.Heap[prom].PromiseResult) != "Iterator return() result must be an object." {
		t.Fatalf("adapt close primitive = %q", errMsg(vm, &vm.Heap[prom].PromiseResult))
	}
	prom, _, _ = adapt(throwing(vm, "close boom"), rt.Undef(), ByClose, nil)
	if vm.Heap[prom].PromiseSt != 2 || errMsg(vm, &vm.Heap[prom].PromiseResult) != "close boom" {
		t.Fatal("adapt close throwing")
	}

	// By resume, the sync generator is stepped directly.
	syncGen := vm.Alloc(rt.Obj{Kind: rt.KindGenerator, GenNextFn: func(_ *rt.VM, mode int, sent rt.Value) (rt.Value, bool, *rt.Value) {
		return sent, true, nil
	}})
	fr := vm.EnterNativeWith(rt.NativeOpIteration, OpAdapt, rt.Undef(), rt.Undef(), []rt.Value{rt.ObjVal(syncGen), rt.NumVal(0), rt.NumVal(21), rt.Undef(), rt.NumVal(0), rt.NumVal(ByResume)})
	st, _ = Step(vm, OpAdapt, fr, rt.Input{Kind: rt.InputStart})
	if st.Kind != rt.StepDone || vm.Peek(st.Value.ID, vm.Names.Value).Num != 21 {
		t.Fatalf("adapt by resume = %+v", st)
	}
	vm.PopFrame()

	// Settling something that is not a promise does nothing.
	plain := vm.NewObject()
	settlePromise(vm, plain, 1, rt.NumVal(1))
	settlePromise(vm, rt.ID(len(vm.Heap)+10), 1, rt.NumVal(1))
	if vm.Heap[plain].PromiseSt != 0 {
		t.Fatal("non-promise settled")
	}
	if len(vm.Frames) != 0 {
		t.Fatalf("frames leaked: %d", len(vm.Frames))
	}
}

// --- async opening ---------------------------------------------------------

func TestAsyncOpenStepPaths(t *testing.T) {
	vm := rt.NewVM()
	caller := withCaller(vm)
	base := vm.Frames[caller.Idx].Base
	asyncOpen := func(src rt.Value) (rt.Step, *rt.Value, int) {
		fr := vm.EnterNativeWith(rt.NativeOpIteration, OpAsyncOpen, rt.Undef(), rt.Undef(), []rt.Value{rt.Undef(), rt.Undef(), rt.NumVal(0), rt.NumVal(0), src, rt.NumVal(0)})
		extraAt := vm.Frames[fr.Idx].Base + slotExtra
		var extra int
		input := rt.Input{Kind: rt.InputStart}
		for {
			st, thrown := Step(vm, OpAsyncOpen, fr, input)
			extra = int(vm.Stack[extraAt].Get().Num)
			if thrown != nil || st.Kind == rt.StepDone || st.Kind == rt.StepDoneEmpty {
				vm.PopFrame()
				return st, thrown, extra
			}
			res, err := vm.Call(st.Callee.Get(), st.This.Get(), nil)
			if err != nil {
				input = rt.Input{Kind: rt.InputThrew, Error: *err}
			} else {
				input = rt.Input{Kind: rt.InputReturned, Slot: rt.PackSlot(res)}
			}
		}
	}
	asyncIt := rt.ObjVal(vm.NewObject())
	syncIt := rt.ObjVal(vm.NewObject())

	// [Symbol.asyncIterator] wins over [Symbol.iterator].
	both := vm.NewObject()
	vm.Define(both, pstr.SymAsyncIterator, returning(vm, asyncIt))
	vm.Define(both, pstr.SymIterator, returning(vm, syncIt))
	st, thrown, extra := asyncOpen(rt.ObjVal(both))
	if thrown != nil || st.Value.ID != asyncIt.ID || extra != 0 || vm.Stack[base].Get().ID != asyncIt.ID {
		t.Fatalf("async iterator preferred: %+v %q extra=%d", st, errMsg(vm, thrown), extra)
	}
	// A null [Symbol.asyncIterator] falls back to the sync one, marking it for adapting.
	nullAsync := vm.NewObject()
	vm.Define(nullAsync, pstr.SymAsyncIterator, rt.Null())
	vm.Define(nullAsync, pstr.SymIterator, returning(vm, syncIt))
	if st, thrown, extra = asyncOpen(rt.ObjVal(nullAsync)); thrown != nil || st.Value.ID != syncIt.ID || extra != 1 {
		t.Fatal("sync fallback")
	}
	// Getters on either symbol.
	asyncGetter := vm.NewObject()
	vm.DefineAccessor(asyncGetter, pstr.SymAsyncIterator, getterOf(vm, returning(vm, asyncIt)), rt.Undef())
	if st, thrown, extra = asyncOpen(rt.ObjVal(asyncGetter)); thrown != nil || st.Value.ID != asyncIt.ID || extra != 0 {
		t.Fatal("async getter")
	}
	asyncGetterNull := vm.NewObject()
	vm.DefineAccessor(asyncGetterNull, pstr.SymAsyncIterator, getterOf(vm, rt.Undef()), rt.Undef())
	vm.Define(asyncGetterNull, pstr.SymIterator, returning(vm, syncIt))
	if st, thrown, extra = asyncOpen(rt.ObjVal(asyncGetterNull)); thrown != nil || st.Value.ID != syncIt.ID || extra != 1 {
		t.Fatal("async getter returning undefined falls back")
	}
	syncGetter := vm.NewObject()
	vm.DefineAccessor(syncGetter, pstr.SymIterator, getterOf(vm, returning(vm, syncIt)), rt.Undef())
	if st, thrown, extra = asyncOpen(rt.ObjVal(syncGetter)); thrown != nil || st.Value.ID != syncIt.ID || extra != 1 {
		t.Fatal("sync getter")
	}
	bothGetters := vm.NewObject()
	vm.DefineAccessor(bothGetters, pstr.SymAsyncIterator, getterOf(vm, rt.Null()), rt.Undef())
	vm.DefineAccessor(bothGetters, pstr.SymIterator, getterOf(vm, returning(vm, syncIt)), rt.Undef())
	if st, thrown, extra = asyncOpen(rt.ObjVal(bothGetters)); thrown != nil || st.Value.ID != syncIt.ID || extra != 1 {
		t.Fatal("both getters")
	}

	badAsyncGetter := vm.NewObject()
	vm.DefineAccessor(badAsyncGetter, pstr.SymAsyncIterator, rt.NumVal(1), rt.Undef())
	badSyncGetter := vm.NewObject()
	vm.DefineAccessor(badSyncGetter, pstr.SymIterator, rt.NumVal(1), rt.Undef())
	badSyncAfterNull := vm.NewObject()
	vm.DefineAccessor(badSyncAfterNull, pstr.SymAsyncIterator, getterOf(vm, rt.Null()), rt.Undef())
	vm.DefineAccessor(badSyncAfterNull, pstr.SymIterator, rt.NumVal(1), rt.Undef())
	nonCallable := vm.NewObject()
	vm.Define(nonCallable, pstr.SymAsyncIterator, rt.NumVal(1))
	primResult := vm.NewObject()
	vm.Define(primResult, pstr.SymAsyncIterator, returning(vm, rt.NumVal(1)))
	throwsOpen := vm.NewObject()
	vm.Define(throwsOpen, pstr.SymIterator, throwing(vm, "async open boom"))
	for _, c := range []struct {
		name string
		src  rt.Value
		want string
	}{
		{"primitive", rt.NumVal(1), "Value is not async iterable."},
		{"no methods", rt.ObjVal(vm.NewObject()), "Async iterator method must be a function."},
		{"non-callable async getter", rt.ObjVal(badAsyncGetter), "Getter must be a function."},
		{"non-callable sync getter", rt.ObjVal(badSyncGetter), "Getter must be a function."},
		{"non-callable sync getter after null", rt.ObjVal(badSyncAfterNull), "Getter must be a function."},
		{"non-callable method", rt.ObjVal(nonCallable), "Async iterator method must be a function."},
		{"primitive result", rt.ObjVal(primResult), "Async iterator method result must be an object."},
		{"throwing method", rt.ObjVal(throwsOpen), "async open boom"},
	} {
		if _, thrown, _ := asyncOpen(c.src); errMsg(vm, thrown) != c.want {
			t.Errorf("%s: got %q, want %q", c.name, errMsg(vm, thrown), c.want)
		}
	}
	fr := vm.EnterNativeWith(rt.NativeOpIteration, OpAsyncOpen, rt.Undef(), rt.Undef(), make([]rt.Value, 6))
	if st, _ := Step(vm, OpAsyncOpen, fr, rt.Input{Kind: rt.InputKind(9)}); st.Kind != rt.StepDoneEmpty {
		t.Fatal("unknown input")
	}
}

// --- result reading --------------------------------------------------------

func TestResultStepPaths(t *testing.T) {
	vm := rt.NewVM()
	read := func(r rt.Value, mode int) (rt.Step, *rt.Value) {
		return run(vm, OpResult, rt.Undef(), rt.Undef(), r, rt.NumVal(float64(mode)), rt.NumVal(0), rt.Undef())
	}
	mk := func(doneGetter bool, done rt.Value, valueGetter bool, value rt.Value) rt.Value {
		id := vm.NewObject()
		if doneGetter {
			vm.DefineAccessor(id, vm.Names.Done, getterOf(vm, done), rt.Undef())
		} else {
			vm.Define(id, vm.Names.Done, done)
		}
		if valueGetter {
			vm.DefineAccessor(id, vm.Names.Value, getterOf(vm, value), rt.Undef())
		} else {
			vm.Define(id, vm.Names.Value, value)
		}
		return rt.ObjVal(id)
	}

	for _, dg := range []bool{false, true} {
		for _, vg := range []bool{false, true} {
			// Not done: the value, or [value, false] for parts.
			st, thrown := read(mk(dg, rt.NumVal(0), vg, rt.NumVal(5)), forItem)
			if thrown != nil || st.Value.Num != 5 {
				t.Fatalf("item dg=%v vg=%v", dg, vg)
			}
			st, _ = read(mk(dg, rt.BoolVal(false), vg, rt.NumVal(6)), forParts)
			if v, done := PartsOf(vm, rt.PackSlot(st.Value)); v.Num != 6 || done {
				t.Fatalf("parts dg=%v vg=%v", dg, vg)
			}
			st, _ = read(mk(dg, rt.BoolVal(false), vg, rt.NumVal(7)), forDelegate)
			if st.Value.Num != 7 {
				t.Fatalf("delegate dg=%v vg=%v", dg, vg)
			}
			// Done: an item read stops before the value; parts still read it.
			calls := 0
			counting := vm.NewNative(func(*rt.VM, rt.Value, []rt.Value) (rt.Value, *rt.Value) {
				calls++
				return rt.NumVal(8), nil
			})
			doneObj := mk(dg, vm.StringVal("yes"), false, rt.Undef())
			vm.DefineAccessor(doneObj.ID, vm.Names.Value, counting, rt.Undef())
			st, _ = read(doneObj, forItem)
			if v, ok := ItemOf(rt.PackSlot(st.Value)); ok || v.Tag != rt.ValUndef || calls != 0 {
				t.Fatalf("done item dg=%v calls=%d", dg, calls)
			}
			st, _ = read(doneObj, forParts)
			if v, done := PartsOf(vm, rt.PackSlot(st.Value)); v.Num != 8 || !done || calls != 1 {
				t.Fatalf("done parts dg=%v", dg)
			}
			st, _ = read(doneObj, forDelegate)
			if st.Value.Num != 8 || calls != 2 {
				t.Fatalf("done delegate dg=%v", dg)
			}
		}
	}

	if _, thrown := read(rt.NumVal(1), forItem); errMsg(vm, thrown) != "Iterator result must be an object." {
		t.Fatal("primitive result")
	}
	badDone := vm.NewObject()
	vm.DefineAccessor(badDone, vm.Names.Done, rt.NumVal(1), rt.Undef())
	if _, thrown := read(rt.ObjVal(badDone), forItem); errMsg(vm, thrown) != "Getter must be a function." {
		t.Fatal("non-callable done getter")
	}
	badValue := vm.NewObject()
	vm.DefineAccessor(badValue, vm.Names.Value, rt.NumVal(1), rt.Undef())
	if _, thrown := read(rt.ObjVal(badValue), forItem); errMsg(vm, thrown) != "Getter must be a function." {
		t.Fatal("non-callable value getter")
	}
	throwsDone := vm.NewObject()
	vm.DefineAccessor(throwsDone, vm.Names.Done, throwing(vm, "done boom"), rt.Undef())
	if _, thrown := read(rt.ObjVal(throwsDone), forParts); errMsg(vm, thrown) != "done boom" {
		t.Fatal("throwing done getter")
	}
}

// --- delegated methods -----------------------------------------------------

func TestMethodStepPaths(t *testing.T) {
	vm := rt.NewVM()
	method := func(it rt.Value, key rt.Value, arg *rt.Value) (rt.Step, *rt.Value) {
		a, has := rt.Undef(), 0.0
		if arg != nil {
			a, has = *arg, 1
		}
		return run(vm, OpMethod, rt.Undef(), rt.Undef(), it, key, a, rt.NumVal(has), rt.NumVal(rt.ReqReturn), rt.NumVal(0), rt.NumVal(17), rt.NumVal(0))
	}
	retKey := rt.NumVal(float64(vm.Names.Return))

	var gotThis rt.Value
	var gotArgs []rt.Value
	ret := vm.NewNative(func(vm *rt.VM, this rt.Value, args []rt.Value) (rt.Value, *rt.Value) {
		gotThis, gotArgs = this, args
		return rt.NumVal(99), nil
	})
	it := vm.NewObject()
	vm.Define(it, vm.Names.Return, ret)
	arg := rt.NumVal(4)
	st, thrown := method(rt.ObjVal(it), retKey, &arg)
	if thrown != nil || st.Kind != rt.StepDone || st.Value.Num != 99 || gotThis.ID != it || len(gotArgs) != 1 || gotArgs[0].Num != 4 {
		t.Fatal("method with argument")
	}
	st, _ = method(rt.ObjVal(it), retKey, nil)
	if st.Value.Num != 99 || len(gotArgs) != 0 {
		t.Fatal("method without argument")
	}
	viaGetter := vm.NewObject()
	vm.DefineAccessor(viaGetter, vm.Names.Return, getterOf(vm, ret), rt.Undef())
	if st, thrown = method(rt.ObjVal(viaGetter), retKey, &arg); thrown != nil || st.Value.Num != 99 || gotThis.ID != viaGetter {
		t.Fatal("method through a getter")
	}

	// A missing method jumps to the missing target.
	nullGetter := vm.NewObject()
	vm.DefineAccessor(nullGetter, vm.Names.Return, getterOf(vm, rt.Null()), rt.Undef())
	for _, target := range []rt.Value{rt.NumVal(1), rt.ObjVal(vm.NewObject()), rt.ObjVal(nullGetter)} {
		if st, thrown = method(target, retKey, nil); thrown != nil || st.Kind != rt.StepJump || st.Target != 17 {
			t.Fatalf("missing method for %+v", target)
		}
	}

	nonCallable := vm.NewObject()
	vm.Define(nonCallable, vm.Names.Return, rt.NumVal(1))
	if _, thrown = method(rt.ObjVal(nonCallable), retKey, nil); errMsg(vm, thrown) != "Iterator return must be a function." {
		t.Fatalf("non-callable return = %q", errMsg(vm, thrown))
	}
	nonCallableThrow := vm.NewObject()
	vm.Define(nonCallableThrow, vm.Names.Throw, vm.StringVal("x"))
	if _, thrown = method(rt.ObjVal(nonCallableThrow), rt.NumVal(float64(vm.Names.Throw)), nil); errMsg(vm, thrown) != "Iterator throw must be a function." {
		t.Fatalf("non-callable throw = %q", errMsg(vm, thrown))
	}
	badGetter := vm.NewObject()
	vm.DefineAccessor(badGetter, vm.Names.Return, rt.NumVal(1), rt.Undef())
	if _, thrown = method(rt.ObjVal(badGetter), retKey, nil); errMsg(vm, thrown) != "Getter must be a function." {
		t.Fatal("non-callable getter")
	}
	throwsMethod := vm.NewObject()
	vm.Define(throwsMethod, vm.Names.Return, throwing(vm, "method boom"))
	if _, thrown = method(rt.ObjVal(throwsMethod), retKey, nil); errMsg(vm, thrown) != "method boom" {
		t.Fatal("throwing method")
	}
	// A method returning a primitive passes it through unchanged.
	prim := vm.NewObject()
	vm.Define(prim, vm.Names.Return, returning(vm, rt.Null()))
	if st, thrown = method(rt.ObjVal(prim), retKey, nil); thrown != nil || st.Kind != rt.StepDone || st.Value.Tag != rt.ValNull {
		t.Fatal("primitive method result")
	}
	fr := vm.EnterNativeWith(rt.NativeOpIteration, OpMethod, rt.Undef(), rt.Undef(), make([]rt.Value, 8))
	if st, _ := Step(vm, OpMethod, fr, rt.Input{Kind: rt.InputKind(9)}); st.Kind != rt.StepDoneEmpty {
		t.Fatal("unknown input")
	}
	vm.PopFrame()
	if len(vm.Frames) != 0 {
		t.Fatalf("frames leaked: %d", len(vm.Frames))
	}
}

func TestSetCallerSlotBounds(t *testing.T) {
	vm := rt.NewVM()
	// With no caller frame, writes are ignored.
	fr := vm.EnterNativeWith(rt.NativeOpIteration, OpOpen, rt.Undef(), rt.Undef(), []rt.Value{rt.Undef(), rt.Undef(), rt.NumVal(0)})
	setCallerSlot(vm, fr, 0, rt.PackSlot(rt.NumVal(1)))
	if vm.Stack[0].Get().Tag != rt.ValUndef || callerIdx(vm) != 0 {
		t.Fatal("write without caller")
	}
	vm.PopFrame()
	// A target outside the stack is ignored.
	withCaller(vm)
	fr = vm.EnterNativeWith(rt.NativeOpIteration, OpOpen, rt.Undef(), rt.Undef(), []rt.Value{rt.Undef(), rt.Undef(), rt.NumVal(1000)})
	setCallerSlot(vm, fr, 0, rt.PackSlot(rt.NumVal(1)))
	setCallerSlot(vm, fr, -2000, rt.PackSlot(rt.NumVal(1)))
	if callerIdx(vm) != 0 {
		t.Fatal("caller index")
	}
	// A target at an offset writes there.
	vm.Stack[fr.Base(vm)+slotTarget] = rt.PackSlot(rt.NumVal(1))
	setCallerSlot(vm, fr, 0, rt.PackSlot(rt.NumVal(5)))
	if vm.Stack[1].Get().Num != 5 || vm.Stack[0].Get().Num == 5 {
		t.Fatal("offset write")
	}
}
