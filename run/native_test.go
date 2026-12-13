package run

import (
	"errors"
	"strings"
	"testing"
)

type collectForOf struct {
	items   []Value
	stopAt  int
	stopped bool
	throwAt int
}

func (c *collectForOf) Item(vm *VM, _ Frame, x Value) (Flow, error) {
	// Record each yielded item, optionally stopping or throwing at configured indices.
	c.items = append(c.items, x)
	if c.throwAt > 0 && len(c.items) == c.throwAt {
		return Flow{}, ThrowValue(vm.TypeError("body boom"))
	}
	if c.stopAt > 0 && len(c.items) == c.stopAt {
		return FlowStop(NumValue(float64(len(c.items)))), nil
	}
	return FlowNext(), nil
}

func (c *collectForOf) Finish(_ *VM, _ Frame) (Value, error) {
	return NumValue(float64(len(c.items))), nil
}

func (c *collectForOf) Stopped(_ *VM) {
	c.stopped = true
}

func (c *collectForOf) Done(vm *VM, fr Frame) (Step, error) {
	v, err := c.Finish(vm, fr)
	if err != nil {
		return Step{}, err
	}
	return StepDone(v), nil
}

func TestNativeOpCodesAndProto(t *testing.T) {
	// Verify every serializable NativeOp round-trips through Code and NativeOpFromCode.
	for i, op := range serializableNativeOps {
		if int(op.Code()) != i {
			t.Fatalf("op %d has code %d", i, op.Code())
		}
		got, ok := NativeOpFromCode(op.Code())
		if !ok || got != op {
			t.Fatalf("NativeOpFromCode(%d) = (%v, %v), want (%v, true)", op.Code(), got, ok, op)
		}
	}

	// NativeEntryPause and out-of-range codes must not decode from snapshots.
	if _, ok := NativeOpFromCode(NativeEntryPause.Code()); ok {
		t.Fatalf("NativeEntryPause should not be decodable")
	}
	if _, ok := NativeOpFromCode(999); ok {
		t.Fatalf("out-of-range code should not decode")
	}

	proto := Proto()
	if len(proto.Code) != 4 {
		t.Fatalf("expected 4 nop slots in Proto(), got %d", len(proto.Code))
	}
}

func TestFrameAccessorsAndCatching(t *testing.T) {
	// Push a native frame with [callee, this, slot0, slot1] and verify all Frame helpers.
	vm := NewVM(nil, Limits{}, nil)
	callee := vm.Alloc(NewObj(&vm.Realm.FunctionProto, KindOrdinary))
	thisObj := vm.Alloc(NewObj(&vm.Realm.ObjectProto, KindOrdinary))
	if _, err := vm.EnterNative(NativeArrayEach, callee, ObjValue(thisObj), []Value{NumValue(10), UndefValue()}); err != nil {
		t.Fatalf("EnterNative failed: %v", err)
	}
	fr := NewFrame(vm.NativeFrames[0].Base)

	if fr.Callee(vm).Get().Obj != callee || fr.ThisSlot(vm).Get().Obj != thisObj {
		t.Fatalf("unexpected callee or this slot")
	}
	if fr.Index(vm, 0) != 10 {
		t.Fatalf("expected index 10, got %d", fr.Index(vm, 0))
	}
	fr.SetIndex(vm, 1, 25)
	if fr.Index(vm, 1) != 25 {
		t.Fatalf("expected index 25, got %d", fr.Index(vm, 1))
	}

	// Verify Catching registers a throw handler and pushes [fn, this, args...].
	step, err := fr.Catching(vm, PackSlot(ObjValue(callee)), PackSlot(ObjValue(thisObj)), PackSlot(NumValue(7)))
	if err != nil || step.Kind != StepKindCall || step.Argc != 1 {
		t.Fatalf("Catching failed: step=%+v err=%v", step, err)
	}
	if len(vm.Handlers) != 1 || vm.Handlers[0].PC != uint32(NativeThrew) {
		t.Fatalf("expected throw handler to be registered")
	}

	// Verify CatchingList with StepCallSettling.
	step2 := fr.CatchingList(vm, PackSlot(ObjValue(callee)), PackSlot(ObjValue(thisObj)), []Slot{PackSlot(NumValue(1)), PackSlot(NumValue(2))}, StepCallSettling)
	if step2.Kind != StepKindCallSettling || step2.Argc != 2 {
		t.Fatalf("CatchingList failed: step=%+v", step2)
	}
}

func TestEntryReadPlainAndGetter(t *testing.T) {
	// Verify synchronous ReadEntry on an object with plain "0" and "1" properties.
	vm := NewVM(nil, Limits{}, nil)
	callee := vm.Alloc(NewObj(&vm.Realm.FunctionProto, KindOrdinary))
	_, _ = vm.EnterNative(NativeFillCollection, callee, UndefValue(), []Value{UndefValue(), NumValue(0), UndefValue()})
	fr := NewFrame(vm.NativeFrames[0].Base)

	entry := vm.Alloc(NewObj(&vm.Realm.ObjectProto, KindOrdinary))
	vm.DefineFlags(entry, vm.Atoms.Intern("0"), vm.StrVal("k"), 0)
	vm.DefineFlags(entry, vm.Atoms.Intern("1"), NumValue(42), 0)

	res, err := ReadEntry(vm, fr, ObjValue(entry), 0)
	if err != nil || res.Pending {
		t.Fatalf("ReadEntry plain failed: res=%+v err=%v", res, err)
	}
	if vm.Text(res.Key.Str) != "k" || res.Val.Num != 42 {
		t.Fatalf("unexpected entry pair: key=%+v val=%+v", res.Key, res.Val)
	}
	if KeptEntry(vm, fr, 0).Obj != entry {
		t.Fatalf("KeptEntry mismatch")
	}

	// Verify stepping ReadEntry + EntryRead when "0" and "1" are program getters.
	entry2 := vm.Alloc(NewObj(&vm.Realm.ObjectProto, KindOrdinary))
	g0 := newPlainClosure(vm, "get 0")
	g1 := newPlainClosure(vm, "get 1")
	vm.DefineAccessorHalf(entry2, vm.Atoms.Intern("0"), false, ObjValue(g0), true)
	vm.DefineAccessorHalf(entry2, vm.Atoms.Intern("1"), false, ObjValue(g1), true)

	res, err = ReadEntry(vm, fr, ObjValue(entry2), 0)
	if err != nil || !res.Pending || res.Flow == nil || res.Flow.Kind != FlowKindCall {
		t.Fatalf("expected pending getter 0 call, got res=%+v err=%v", res, err)
	}
	res, err = EntryRead(vm, fr, vm.StrVal("dynK"), 0)
	if err != nil || !res.Pending {
		t.Fatalf("expected pending getter 1 call, got res=%+v err=%v", res, err)
	}
	res, err = EntryRead(vm, fr, NumValue(99), 0)
	if err != nil || res.Pending || vm.Text(res.Key.Str) != "dynK" || res.Val.Num != 99 {
		t.Fatalf("expected final pair (dynK, 99), got res=%+v err=%v", res, err)
	}
}

func TestForOfArrayAndGeneratorAndCustomClose(t *testing.T) {
	// Test native array iteration including holes replaced by undefined.
	vm := NewVM(nil, Limits{}, nil)
	callee := vm.Alloc(NewObj(&vm.Realm.FunctionProto, KindOrdinary))
	arr := vm.Alloc(&Obj{
		Kind:       KindArray,
		ArrayItems: []Value{NumValue(1), UninitValue(), NumValue(3)},
	})
	_, _ = EnterForOf(vm, NativeArrayFromIterable, callee, UndefValue(), ObjValue(arr), nil)
	fr := NewFrame(vm.NativeFrames[0].Base)

	col := &collectForOf{}
	step, err := ForOfStep(col, vm, fr, InputStart())
	if err != nil || step.Kind != StepKindDone || step.Val.Num != 3 {
		t.Fatalf("array ForOfStep failed: step=%+v err=%v", step, err)
	}
	if len(col.items) != 3 || col.items[1].Kind != ValUndef {
		t.Fatalf("expected hole to become undefined, got %+v", col.items)
	}

	// Test generator early stop closes the suspended generator.
	gen := vm.Alloc(&Obj{
		Kind:     KindGenerator,
		GenState: GenSuspendedStart,
		GenItems: []Value{NumValue(10), NumValue(20), NumValue(30)},
	})
	_, _ = EnterForOfRecord(vm, NativeIterConsume, callee, UndefValue(), ObjValue(gen), UndefValue(), nil)
	fr2 := NewFrame(vm.NativeFrames[1].Base)
	col2 := &collectForOf{stopAt: 2}
	step, err = ForOfStep(col2, vm, fr2, InputStart())
	if err != nil || step.Kind != StepKindDone || step.Val.Num != 2 || !col2.stopped {
		t.Fatalf("generator stop ForOfStep failed: step=%+v stopped=%v err=%v", step, col2.stopped, err)
	}
	if vm.Heap[gen].GenState != GenCompleted {
		t.Fatalf("expected generator to be completed after early stop")
	}

	// Test custom iterator record with next() and return() on early stop.
	nextFn := newPlainClosure(vm, "next")
	retFn := newPlainClosure(vm, "return")
	customIt := vm.Alloc(NewObj(&vm.Realm.ObjectProto, KindOrdinary))
	vm.DefineFlags(customIt, vm.Names.Next, ObjValue(nextFn), 0)
	vm.DefineFlags(customIt, vm.Names.Return, ObjValue(retFn), 0)

	_, _ = EnterForOfRecord(vm, NativeIterConsume, callee, UndefValue(), ObjValue(customIt), ObjValue(nextFn), nil)
	fr3 := NewFrame(vm.NativeFrames[2].Base)
	col3 := &collectForOf{stopAt: 1}

	// Step 1: calls next().
	step, err = ForOfStep(col3, vm, fr3, InputStart())
	if err != nil || step.Kind != StepKindCall {
		t.Fatalf("expected next() call, got step=%+v err=%v", step, err)
	}
	// Step 2: deliver {done: false, value: 77} -> body stops -> calls return().
	resObj := vm.Alloc(NewObj(&vm.Realm.ObjectProto, KindOrdinary))
	vm.DefineFlags(resObj, vm.Names.Done, BoolValue(false), 0)
	vm.DefineFlags(resObj, vm.Names.Value, NumValue(77), 0)
	step, err = ForOfStep(col3, vm, fr3, InputReturned(PackSlot(ObjValue(resObj))))
	if err != nil || step.Kind != StepKindCallUncounted {
		t.Fatalf("expected return() uncounted call, got step=%+v err=%v", step, err)
	}
	// Step 3: return() yields an object -> loop finishes cleanly.
	retObj := vm.Alloc(NewObj(&vm.Realm.ObjectProto, KindOrdinary))
	step, err = ForOfStep(col3, vm, fr3, InputReturned(PackSlot(ObjValue(retObj))))
	if err != nil || step.Kind != StepKindDone || step.Val.Num != 1 || !col3.stopped {
		t.Fatalf("expected clean stop after return(), got step=%+v stopped=%v err=%v", step, col3.stopped, err)
	}
}

func TestCallListAndEntryPause(t *testing.T) {
	// Push a CallList with 2 calls of arity 2 and step it through to completion.
	vm := NewVM(nil, Limits{}, nil)
	callee := vm.Alloc(NewObj(&vm.Realm.FunctionProto, KindOrdinary))
	cb := newPlainClosure(vm, "cb")
	calls := []Value{NumValue(1), NumValue(2), NumValue(3), NumValue(4)}
	_, _ = EnterCallList(vm, callee, ObjValue(cb), NullValue(), 2, calls, NumValue(999))
	base := vm.NativeFrames[0].Base

	step, err := StepOp(vm, NativeCallList, 0, base, InputStart())
	if err != nil || step.Kind != StepKindCall || step.Argc != 2 {
		t.Fatalf("first CallList step failed: step=%+v err=%v", step, err)
	}
	step, err = StepOp(vm, NativeCallList, 0, base, InputReturned(PackSlot(UndefValue())))
	if err != nil || step.Kind != StepKindCall || step.Argc != 2 {
		t.Fatalf("second CallList step failed: step=%+v err=%v", step, err)
	}
	step, err = StepOp(vm, NativeCallList, 0, base, InputReturned(PackSlot(UndefValue())))
	if err != nil || step.Kind != StepKindDone || step.Val.Num != 999 || vm.BytecodeCount != 1 {
		t.Fatalf("final CallList step failed: step=%+v bc=%d err=%v", step, vm.BytecodeCount, err)
	}

	// NativeEntryPause with sub == 0 returns StepPause.
	pauseStep, err := StepOp(vm, NativeEntryPause, 0, base, InputStart())
	if err != nil || pauseStep.Kind != StepKindPause {
		t.Fatalf("expected StepPause, got %+v err=%v", pauseStep, err)
	}
}

func TestForOfCustomSymbolIteratorThrowAndAfterLoop(t *testing.T) {
	// Test opening a custom iterable via Symbol.iterator and closing on body throw.
	vm := NewVM(nil, Limits{}, nil)
	callee := vm.Alloc(NewObj(&vm.Realm.FunctionProto, KindOrdinary))
	iterMethod := newPlainClosure(vm, "symIter")
	nextFn := newPlainClosure(vm, "next")
	retFn := newPlainClosure(vm, "return")

	iterable := vm.Alloc(NewObj(&vm.Realm.ObjectProto, KindOrdinary))
	vm.DefineFlags(iterable, SymIterator, ObjValue(iterMethod), 0)
	iterator := vm.Alloc(NewObj(&vm.Realm.ObjectProto, KindOrdinary))
	vm.DefineFlags(iterator, vm.Names.Next, ObjValue(nextFn), 0)
	vm.DefineFlags(iterator, vm.Names.Return, ObjValue(retFn), 0)

	_, _ = EnterForOf(vm, NativeArrayFromIterable, callee, UndefValue(), ObjValue(iterable), nil)
	fr := NewFrame(vm.NativeFrames[0].Base)
	col := &collectForOf{throwAt: 1}

	// Start calls [Symbol.iterator]().
	step, err := ForOfStep(col, vm, fr, InputStart())
	if err != nil || step.Kind != StepKindCallUncounted {
		t.Fatalf("expected Symbol.iterator call, got step=%+v err=%v", step, err)
	}
	// Returning iterator calls next().
	step, err = ForOfStep(col, vm, fr, InputReturned(PackSlot(ObjValue(iterator))))
	if err != nil || step.Kind != StepKindCall {
		t.Fatalf("expected next() call after open, got step=%+v err=%v", step, err)
	}
	// Returning item causes body throw -> closes iterator via return().
	resObj := vm.Alloc(NewObj(&vm.Realm.ObjectProto, KindOrdinary))
	vm.DefineFlags(resObj, vm.Names.Done, BoolValue(false), 0)
	vm.DefineFlags(resObj, vm.Names.Value, NumValue(5), 0)
	step, err = ForOfStep(col, vm, fr, InputReturned(PackSlot(ObjValue(resObj))))
	if err != nil || step.Kind != StepKindCallUncounted {
		t.Fatalf("expected return() call on body throw, got step=%+v err=%v", step, err)
	}
	// Even if return() throws, the original body error is preserved.
	_, err = ForOfStep(col, vm, fr, InputThrew(vm.TypeError("close boom")))
	if err == nil {
		t.Fatalf("expected original body error to be rethrown")
	}
	ev, _ := UnwrapVMError(err)
	eid, _ := ev.AsObj()
	if got := vm.ErrorToString(eid); !strings.Contains(got, "body boom") {
		t.Fatalf("expected original body error, got %s", got)
	}

	// Test EnterAfterLoopSub jumps straight to After.
	_, _ = EnterAfterLoopSub(vm, NativeArrays, 2, callee, UndefValue(), nil)
	frAfter := NewFrame(vm.NativeFrames[1].Base)
	frAfter.SetSlot(vm, 0, PackSlot(NumValue(1)))
	step, err = ForOfStep(col, vm, frAfter, InputStart())
	if err != nil || step.Kind != StepKindDone {
		t.Fatalf("EnterAfterLoopSub failed: step=%+v err=%v", step, err)
	}
}

// plainForOf implements only the required ForOf hooks; item scripts each body call.
type plainForOf struct {
	items     []Value
	item      func(n int, x Value) (Flow, error)
	finishErr error
}

func (c *plainForOf) Item(_ *VM, _ Frame, x Value) (Flow, error) {
	c.items = append(c.items, x)
	if c.item != nil {
		return c.item(len(c.items), x)
	}
	return FlowNext(), nil
}

func (c *plainForOf) Finish(_ *VM, _ Frame) (Value, error) {
	if c.finishErr != nil {
		return UndefValue(), c.finishErr
	}
	return NumValue(float64(len(c.items))), nil
}

// hookedForOf adds the Returned and After hooks.
type hookedForOf struct {
	plainForOf
	returned []Value
	after    int
}

func (c *hookedForOf) Returned(_ *VM, _ Frame, r Slot) (Flow, error) {
	c.returned = append(c.returned, r.Get())
	return FlowStop(r.Get()), nil
}

func (c *hookedForOf) After(_ *VM, _ Frame, _ Input) (Step, error) {
	c.after++
	return StepDoneEmpty(), nil
}

func newNativeFn(vm *VM, name string, fn NativeFunc) ID {
	proto := vm.Realm.FunctionProto
	return vm.Alloc(&Obj{Proto: &proto, Kind: KindNative, Native: &NativeData{Name: name, Fn: fn}})
}

func throwingGetter(vm *VM) Value {
	return ObjValue(newNativeFn(vm, "boom", func(vm *VM, _ NativeArgs) (Value, error) {
		return UndefValue(), ThrowValue(vm.TypeError("getter boom"))
	}))
}

func plainObj(vm *VM) ID {
	return vm.Alloc(NewObj(&vm.Realm.ObjectProto, KindOrdinary))
}

func iterResult(vm *VM, done bool, v Value) Value {
	r := plainObj(vm)
	vm.DefineFlags(r, vm.Names.Done, BoolValue(done), 0)
	vm.DefineFlags(r, vm.Names.Value, v, 0)
	return ObjValue(r)
}

// forOfFrame pushes a ForOf frame over source and returns it.
func forOfFrame(vm *VM, source Value) Frame {
	callee := plainObj(vm)
	_, _ = EnterForOf(vm, NativeArrayFromIterable, callee, UndefValue(), source, nil)
	return NewFrame(vm.NativeFrames[len(vm.NativeFrames)-1].Base)
}

// recordFrame pushes a ForOf frame over an open iterator record, optionally forcing its phase.
func recordFrame(vm *VM, it, next Value, phase int) Frame {
	callee := plainObj(vm)
	_, _ = EnterForOfRecord(vm, NativeIterConsume, callee, UndefValue(), it, next, nil)
	fr := NewFrame(vm.NativeFrames[len(vm.NativeFrames)-1].Base)
	if phase >= 0 {
		fr.SetIndex(vm, loopPhase, phase)
	}
	return fr
}

func wantThrown(t *testing.T, vm *VM, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected thrown %q, got nil", want)
	}
	v, ok := UnwrapVMError(err)
	if !ok {
		t.Fatalf("expected VM throw %q, got %v", want, err)
	}
	got := vm.QuietString(v)
	if id, isObj := v.AsObj(); isObj && vm.Heap[id].Kind == KindError {
		got = vm.ErrorToString(id)
	}
	if !strings.Contains(got, want) {
		t.Fatalf("expected thrown %q, got %q", want, got)
	}
}

func TestNativeRegistrationAndDispatch(t *testing.T) {
	if InputFinished(PackSlot(NumValue(1))).Kind != InputKindFinished || StepPushed().Kind != StepKindPushed ||
		StepDoneEmpty().Kind != StepKindDoneEmpty {
		t.Fatalf("unexpected constructor kinds")
	}

	var saved [len(nativeSteps)]*StepFunc
	for i := range nativeSteps {
		saved[i] = nativeSteps[i].Load()
	}
	defer func() {
		for i := range nativeSteps {
			nativeSteps[i].Store(saved[i])
		}
	}()

	vm := NewVM(nil, Limits{}, nil)
	if _, err := StepFrame(vm, InputStart()); err == nil || err.Error() != "no native frame to step" {
		t.Fatalf("expected empty-frames error, got %v", err)
	}

	// Ops without an installed step fail.
	nativeSteps[NativeArrayEach].Store(nil)
	if _, err := StepOp(vm, NativeArrayEach, 0, 0, InputStart()); err == nil || !strings.Contains(err.Error(), "no step installed") {
		t.Fatalf("expected missing-step error, got %v", err)
	}
	if _, err := StepOp(vm, NativeOp(250), 0, 0, InputStart()); err == nil {
		t.Fatalf("expected out-of-range op error")
	}

	// A registered step receives the frame's sub-op.
	RegisterStep(NativeArrayEach, func(vm *VM, sub uint16, fr Frame, _ Input) (Step, error) {
		return StepDone(NumValue(float64(sub) + fr.Get(vm, 0).Num)), nil
	})
	_, _ = vm.EnterNativeSub(NativeArrayEach, 3, plainObj(vm), UndefValue(), []Value{NumValue(10)})
	if step, err := StepFrame(vm, InputStart()); err != nil || step.Kind != StepKindDone || step.Val.Num != 13 {
		t.Fatalf("expected registered step, got %+v %v", step, err)
	}

	// RegisterForOf drives a ForOf through StepFrame.
	col := &collectForOf{}
	RegisterForOf(NativeArrayFromIterable, col)
	arr := vm.Alloc(&Obj{Kind: KindArray, ArrayItems: []Value{NumValue(1), NumValue(2)}})
	forOfFrame(vm, ObjValue(arr))
	if step, err := StepFrame(vm, InputStart()); err != nil || step.Val.Num != 2 || len(col.items) != 2 {
		t.Fatalf("expected ForOf step, got %+v %v", step, err)
	}

	// NativeEntryPause cannot be registered.
	func() {
		defer func() {
			if r := recover(); r == nil {
				t.Fatalf("expected RegisterStep(NativeEntryPause) to panic")
			}
		}()
		RegisterStep(NativeEntryPause, nil)
	}()

	// Entry pauses with a host call need a host to block on.
	if _, err := StepOp(vm, NativeEntryPause, 4, 0, InputStart()); err == nil || !strings.Contains(err.Error(), "host call 4") {
		t.Fatalf("expected host-call error, got %v", err)
	}
	vm.Host.BlockStep = func(_ *VM, sub uint16) (Step, error) { return StepDone(NumValue(float64(sub))), nil }
	if step, err := StepOp(vm, NativeEntryPause, 4, 0, InputStart()); err != nil || step.Val.Num != 4 {
		t.Fatalf("expected BlockStep result, got %+v %v", step, err)
	}
	vm.Host = nil
	if _, err := StepOp(vm, NativeEntryPause, 1, 0, InputStart()); err == nil {
		t.Fatalf("expected error without a host")
	}
}

func TestForOfPlainHooks(t *testing.T) {
	vm := NewVM(nil, Limits{}, nil)
	arr := ObjValue(vm.Alloc(&Obj{Kind: KindArray, ArrayItems: []Value{NumValue(1), NumValue(2)}}))

	// Without a Done hook the loop finishes with Finish, or its error.
	c := &plainForOf{}
	if step, err := ForOfStep(c, vm, forOfFrame(vm, arr), InputStart()); err != nil || step.Kind != StepKindDone || step.Val.Num != 2 {
		t.Fatalf("expected Finish result, got %+v %v", step, err)
	}
	c = &plainForOf{finishErr: errors.New("finish failed")}
	if _, err := ForOfStep(c, vm, forOfFrame(vm, arr), InputStart()); err == nil || err.Error() != "finish failed" {
		t.Fatalf("expected Finish error, got %v", err)
	}

	// A body call returns to the loop; without a Returned hook the loop goes on.
	c = &plainForOf{item: func(n int, _ Value) (Flow, error) {
		if n == 1 {
			return FlowCall(StepCall(7)), nil
		}
		return FlowNext(), nil
	}}
	fr := forOfFrame(vm, arr)
	if step, err := ForOfStep(c, vm, fr, InputStart()); err != nil || step.Kind != StepKindCall || step.Argc != 7 ||
		fr.Index(vm, loopPhase) != phaseBody {
		t.Fatalf("expected body call, got %+v %v", step, err)
	}
	if step, err := ForOfStep(c, vm, fr, InputReturned(PackSlot(NumValue(0)))); err != nil || step.Val.Num != 2 {
		t.Fatalf("expected loop to continue, got %+v %v", step, err)
	}

	// After the loop, a frame without an After hook finishes with undefined.
	if step, err := ForOfStep(c, vm, fr, InputStart()); err != nil || step.Kind != StepKindDone || step.Val.Kind != ValUndef {
		t.Fatalf("expected undefined after loop, got %+v %v", step, err)
	}

	// A body failure that is not a throw ends the run without closing.
	c = &plainForOf{item: func(int, Value) (Flow, error) { return Flow{}, errors.New("host failure") }}
	if _, err := ForOfStep(c, vm, forOfFrame(vm, arr), InputStart()); err == nil || err.Error() != "host failure" {
		t.Fatalf("expected host failure, got %v", err)
	}

	// The Returned and After hooks take over when present.
	h := &hookedForOf{plainForOf: plainForOf{item: func(int, Value) (Flow, error) { return FlowCall(StepCall(0)), nil }}}
	fr = forOfFrame(vm, arr)
	if _, err := ForOfStep(h, vm, fr, InputStart()); err != nil {
		t.Fatalf("unexpected error %v", err)
	}
	if step, err := ForOfStep(h, vm, fr, InputReturned(PackSlot(NumValue(5)))); err != nil || step.Val.Num != 5 || len(h.returned) != 1 {
		t.Fatalf("expected Returned hook to stop, got %+v %v", step, err)
	}
	fr.SetIndex(vm, loopPhase, phaseAfter)
	if step, err := ForOfStep(h, vm, fr, InputStart()); err != nil || step.Kind != StepKindDoneEmpty || h.after != 1 {
		t.Fatalf("expected After hook, got %+v %v", step, err)
	}
}

func TestForOfInputKinds(t *testing.T) {
	vm := NewVM(nil, Limits{}, nil)
	it := ObjValue(plainObj(vm))
	c := &plainForOf{}

	// Finished in the step phase finishes the loop; elsewhere it closes.
	if step, err := ForOfStep(c, vm, recordFrame(vm, it, UndefValue(), phaseStep), InputFinished(PackSlot(UndefValue()))); err != nil || step.Val.Num != 0 {
		t.Fatalf("expected loop done, got %+v %v", step, err)
	}
	fr := recordFrame(vm, it, UndefValue(), phaseStepping)
	fr.Set(vm, loopStash, NumValue(4))
	if step, err := ForOfStep(c, vm, fr, InputFinished(PackSlot(UndefValue()))); err != nil || step.Val.Num != 4 {
		t.Fatalf("expected close with stash, got %+v %v", step, err)
	}

	// Throws while closing propagate; throws in other non-body phases close.
	if _, err := ForOfStep(c, vm, recordFrame(vm, it, UndefValue(), phaseClosing), InputThrew(vm.StrVal("x"))); err == nil {
		t.Fatalf("expected throw while closing")
	}
	fr = recordFrame(vm, it, UndefValue(), phaseClosingThrow)
	fr.Set(vm, loopStash, vm.StrVal("orig"))
	_, err := ForOfStep(c, vm, fr, InputThrew(vm.StrVal("other")))
	wantThrown(t, vm, err, "orig")

	// A fatal VM error skips closing on a body throw.
	vm.Fatal = &FatalError{Kind: DiagTimeout, Message: "t"}
	_, err = ForOfStep(c, vm, recordFrame(vm, it, UndefValue(), phaseBody), InputThrew(vm.StrVal("late")))
	wantThrown(t, vm, err, "late")
	vm.Fatal = nil

	// An iterator that is not an object closes immediately, and steps to nothing.
	fr = recordFrame(vm, NumValue(1), UndefValue(), phaseBody)
	_, err = ForOfStep(c, vm, fr, InputThrew(vm.StrVal("body")))
	wantThrown(t, vm, err, "body")
	if step, err := ForOfStep(c, vm, recordFrame(vm, NumValue(1), UndefValue(), -1), InputStart()); err != nil || step.Val.Num != 0 {
		t.Fatalf("expected empty loop, got %+v %v", step, err)
	}

	// Built-in iterators close without a call.
	ai := ObjValue(vm.Alloc(&Obj{Kind: KindArrayIter, IterItems: []Value{NumValue(1)}}))
	stop := &plainForOf{item: func(int, Value) (Flow, error) { return FlowStop(NumValue(9)), nil }}
	if step, err := ForOfStep(stop, vm, recordFrame(vm, ai, UndefValue(), -1), InputStart()); err != nil || step.Val.Num != 9 {
		t.Fatalf("expected array iterator close, got %+v %v", step, err)
	}
}

func TestForOfReturnedPhases(t *testing.T) {
	vm := NewVM(nil, Limits{}, nil)
	c := &plainForOf{}
	ret := func(fr Frame, v Value) (Step, error) { return ForOfStep(c, vm, fr, InputReturned(PackSlot(v))) }
	nextFn := ObjValue(newPlainClosure(vm, "next"))

	// Opening: the iterator method's result must be an object.
	_, err := ret(recordFrame(vm, UndefValue(), UndefValue(), phaseOpening), NumValue(1))
	wantThrown(t, vm, err, "Iterator method result must be an object.")

	// Opening: a native 'next' getter that throws fails the open.
	bad := plainObj(vm)
	vm.DefineAccessorHalf(bad, vm.Names.Next, false, throwingGetter(vm), true)
	_, err = ret(recordFrame(vm, UndefValue(), UndefValue(), phaseOpening), ObjValue(bad))
	wantThrown(t, vm, err, "getter boom")

	// Opening: a program 'next' getter is called, then its result must be callable.
	lazy := plainObj(vm)
	vm.DefineAccessorHalf(lazy, vm.Names.Next, false, ObjValue(newPlainClosure(vm, "get next")), true)
	fr := recordFrame(vm, UndefValue(), UndefValue(), phaseOpening)
	if step, err := ret(fr, ObjValue(lazy)); err != nil || step.Kind != StepKindCall || fr.Index(vm, loopPhase) != phaseReadOpened {
		t.Fatalf("expected next getter call, got %+v %v", step, err)
	}
	_, err = ret(fr, NumValue(3))
	wantThrown(t, vm, err, "Iterator next must be a function.")
	fr = recordFrame(vm, ObjValue(lazy), UndefValue(), phaseReadOpened)
	if step, err := ret(fr, nextFn); err != nil || step.Kind != StepKindCall || fr.Index(vm, loopPhase) != phaseStepping {
		t.Fatalf("expected next() call after reading next, got %+v %v", step, err)
	}

	// Stepping: results must be objects, and a done result finishes the loop.
	_, err = ret(recordFrame(vm, ObjValue(lazy), nextFn, phaseStepping), NumValue(1))
	wantThrown(t, vm, err, "is not an object")
	if step, err := ret(recordFrame(vm, ObjValue(lazy), nextFn, phaseStepping), iterResult(vm, true, UndefValue())); err != nil || step.Val.Num != 0 {
		t.Fatalf("expected done result to finish, got %+v %v", step, err)
	}

	// Reading a result: uninitialized means done; a value runs the body.
	if step, err := ret(recordFrame(vm, ObjValue(lazy), nextFn, phaseReadResult), UninitValue()); err != nil || step.Kind != StepKindDone {
		t.Fatalf("expected done on uninit result, got %+v %v", step, err)
	}
	once := &plainForOf{item: func(int, Value) (Flow, error) { return FlowStop(NumValue(1)), nil }}
	fr = recordFrame(vm, NumValue(0), UndefValue(), phaseReadResult)
	if step, err := ForOfStep(once, vm, fr, InputReturned(PackSlot(NumValue(8)))); err != nil || step.Val.Num != 1 || once.items[0].Num != 8 {
		t.Fatalf("expected body on read result, got %+v %v", step, err)
	}

	// Stepping a generator: the resumed value runs the body.
	once.items = nil
	fr = recordFrame(vm, NumValue(0), UndefValue(), phaseStep)
	if step, err := ForOfStep(once, vm, fr, InputReturned(PackSlot(NumValue(6)))); err != nil || step.Val.Num != 1 || once.items[0].Num != 6 {
		t.Fatalf("expected body on step, got %+v %v", step, err)
	}

	// Reading the iterator method: non-callable fails, undefined opens natively, callable is called.
	arr := ObjValue(vm.Alloc(&Obj{Kind: KindArray, ArrayItems: []Value{NumValue(1)}}))
	fr = forOfFrame(vm, arr)
	fr.SetIndex(vm, loopPhase, phaseReadMethod)
	_, err = ret(fr, NumValue(1))
	wantThrown(t, vm, err, "Iterator method must be a function.")
	fr = forOfFrame(vm, arr)
	fr.SetIndex(vm, loopPhase, phaseReadMethod)
	if step, err := ForOfStep(&plainForOf{}, vm, fr, InputReturned(PackSlot(UndefValue()))); err != nil || step.Val.Num != 1 {
		t.Fatalf("expected native open, got %+v %v", step, err)
	}
	fr = forOfFrame(vm, NumValue(1))
	fr.SetIndex(vm, loopPhase, phaseReadMethod)
	_, err = ret(fr, UndefValue())
	wantThrown(t, vm, err, "is not iterable")
	fr = forOfFrame(vm, arr)
	fr.SetIndex(vm, loopPhase, phaseReadMethod)
	if step, err := ret(fr, nextFn); err != nil || step.Kind != StepKindCallUncounted || fr.Index(vm, loopPhase) != phaseOpening {
		t.Fatalf("expected iterator method call, got %+v %v", step, err)
	}

	// Reading next: the getter's result is called.
	fr = recordFrame(vm, ObjValue(lazy), UndefValue(), phaseReadNext)
	if step, err := ret(fr, nextFn); err != nil || step.Kind != StepKindCallUncounted || fr.Index(vm, loopPhase) != phaseStepping {
		t.Fatalf("expected next call, got %+v %v", step, err)
	}

	// Reading return: undefined closes, non-callable fails unless already throwing, callable is called.
	fr = recordFrame(vm, ObjValue(lazy), UndefValue(), phaseReadReturn)
	fr.Set(vm, loopStash, NumValue(2))
	if step, err := ret(fr, UndefValue()); err != nil || step.Val.Num != 2 {
		t.Fatalf("expected close without return, got %+v %v", step, err)
	}
	_, err = ret(recordFrame(vm, ObjValue(lazy), UndefValue(), phaseReadReturn), NumValue(1))
	wantThrown(t, vm, err, "Iterator return must be a function.")
	fr = recordFrame(vm, ObjValue(lazy), UndefValue(), phaseReadReturnThrow)
	fr.Set(vm, loopStash, vm.StrVal("orig"))
	_, err = ret(fr, NumValue(1))
	wantThrown(t, vm, err, "orig")
	fr = recordFrame(vm, ObjValue(lazy), UndefValue(), phaseReadReturnThrow)
	handlers := len(vm.Handlers)
	if step, err := ret(fr, nextFn); err != nil || step.Kind != StepKindCallUncounted || len(vm.Handlers) != handlers+1 {
		t.Fatalf("expected guarded return call, got %+v %v", step, err)
	}

	// Closing: return() must produce an object.
	_, err = ret(recordFrame(vm, ObjValue(lazy), UndefValue(), phaseClosing), NumValue(1))
	wantThrown(t, vm, err, "Iterator return() result must be an object.")

	// Any other phase closes with the stash.
	fr = recordFrame(vm, ObjValue(lazy), UndefValue(), phaseClosingThrow)
	fr.Set(vm, loopStash, vm.StrVal("stashed"))
	_, err = ret(fr, UndefValue())
	wantThrown(t, vm, err, "stashed")
}

func TestForOfOpeningAndStepping(t *testing.T) {
	vm := NewVM(nil, Limits{}, nil)
	c := &plainForOf{}

	// A program Symbol.iterator getter is called before opening; a native one that throws fails.
	src := plainObj(vm)
	vm.DefineAccessorHalf(src, SymIterator, false, ObjValue(newPlainClosure(vm, "get iter")), true)
	fr := forOfFrame(vm, ObjValue(src))
	if step, err := ForOfStep(c, vm, fr, InputStart()); err != nil || step.Kind != StepKindCall || fr.Index(vm, loopPhase) != phaseReadMethod {
		t.Fatalf("expected Symbol.iterator getter call, got %+v %v", step, err)
	}
	src = plainObj(vm)
	vm.DefineAccessorHalf(src, SymIterator, false, throwingGetter(vm), true)
	_, err := ForOfStep(c, vm, forOfFrame(vm, ObjValue(src)), InputStart())
	wantThrown(t, vm, err, "getter boom")

	// A non-callable Symbol.iterator, or a value that is not iterable, fails to open.
	src = plainObj(vm)
	vm.DefineFlags(src, SymIterator, NumValue(1), 0)
	_, err = ForOfStep(c, vm, forOfFrame(vm, ObjValue(src)), InputStart())
	wantThrown(t, vm, err, "Iterator method must be a function.")
	_, err = ForOfStep(c, vm, forOfFrame(vm, NumValue(1)), InputStart())
	wantThrown(t, vm, err, "is not iterable")

	// Built-in iterators and generators open as themselves.
	gen := vm.Alloc(&Obj{Kind: KindGenerator, GenState: GenSuspendedStart, GenItems: []Value{NumValue(1), NumValue(2)}})
	if step, err := ForOfStep(&plainForOf{}, vm, forOfFrame(vm, ObjValue(gen)), InputStart()); err != nil || step.Val.Num != 2 {
		t.Fatalf("expected generator source to run, got %+v %v", step, err)
	}

	// Program generators need an interpreter: stepping fails, and a throwing close swallows the failure.
	progGen := func() Value {
		return ObjValue(vm.Alloc(&Obj{Kind: KindGenerator, GenState: GenSuspendedYield,
			Closure: &Closure{Proto: &FuncProto{Code: []Op{Op(2), OpReturn}}}}))
	}
	if _, err := ForOfStep(c, vm, recordFrame(vm, progGen(), UndefValue(), -1), InputStart()); err == nil {
		t.Fatalf("expected generator resume failure")
	}
	fr = recordFrame(vm, progGen(), UndefValue(), phaseBody)
	_, err = ForOfStep(c, vm, fr, InputThrew(vm.StrVal("body")))
	wantThrown(t, vm, err, "body")
	fr = recordFrame(vm, progGen(), UndefValue(), phaseBody)
	fr.SetIndex(vm, loopPhase, phaseStep)
	stop := &plainForOf{item: func(int, Value) (Flow, error) { return FlowStop(UndefValue()), nil }}
	if _, err := ForOfStep(stop, vm, fr, InputReturned(PackSlot(NumValue(1)))); err == nil {
		t.Fatalf("expected generator close failure")
	}

	// Finished generators close without resuming.
	done := ObjValue(vm.Alloc(&Obj{Kind: KindGenerator, GenState: GenCompleted}))
	if step, err := ForOfStep(stop, vm, recordFrame(vm, done, UndefValue(), phaseStep), InputReturned(PackSlot(NumValue(1)))); err != nil || step.Kind != StepKindDone {
		t.Fatalf("expected completed generator close, got %+v %v", step, err)
	}

	// Custom iterators read next directly: program getters are called, native ones run, data is called.
	it := plainObj(vm)
	vm.DefineAccessorHalf(it, vm.Names.Next, false, ObjValue(newPlainClosure(vm, "get next")), true)
	fr = recordFrame(vm, ObjValue(it), UndefValue(), -1)
	if step, err := ForOfStep(c, vm, fr, InputStart()); err != nil || step.Kind != StepKindCall || fr.Index(vm, loopPhase) != phaseReadNext {
		t.Fatalf("expected next getter call, got %+v %v", step, err)
	}
	it = plainObj(vm)
	vm.DefineAccessorHalf(it, vm.Names.Next, false, throwingGetter(vm), true)
	_, err = ForOfStep(c, vm, recordFrame(vm, ObjValue(it), UndefValue(), -1), InputStart())
	wantThrown(t, vm, err, "getter boom")
	helper := ObjValue(vm.Alloc(&Obj{Kind: KindIterHelper}))
	if step, err := ForOfStep(c, vm, recordFrame(vm, helper, UndefValue(), -1), InputStart()); err != nil || step.Kind != StepKindCallUncounted {
		t.Fatalf("expected uncounted helper next call, got %+v %v", step, err)
	}
}

func TestForOfClosing(t *testing.T) {
	vm := NewVM(nil, Limits{}, nil)
	stop := &plainForOf{item: func(int, Value) (Flow, error) { return FlowStop(NumValue(3)), nil }}

	// A program 'return' getter is called first, recording which close is underway.
	for _, throwing := range []bool{false, true} {
		it := plainObj(vm)
		vm.DefineAccessorHalf(it, vm.Names.Return, false, ObjValue(newPlainClosure(vm, "get return")), true)
		fr := recordFrame(vm, ObjValue(it), UndefValue(), phaseStep)
		var step Step
		var err error
		want := phaseReadReturn
		if throwing {
			want = phaseReadReturnThrow
			fr.SetIndex(vm, loopPhase, phaseBody)
			step, err = ForOfStep(stop, vm, fr, InputThrew(vm.StrVal("x")))
		} else {
			step, err = ForOfStep(stop, vm, fr, InputReturned(PackSlot(NumValue(1))))
		}
		if err != nil || step.Kind != StepKindCall || fr.Index(vm, loopPhase) != want {
			t.Fatalf("throwing=%v: expected return getter call, got %+v %v", throwing, step, err)
		}
	}

	// A native 'return' getter that throws fails the close.
	it := plainObj(vm)
	vm.DefineAccessorHalf(it, vm.Names.Return, false, throwingGetter(vm), true)
	_, err := ForOfStep(stop, vm, recordFrame(vm, ObjValue(it), UndefValue(), phaseStep), InputReturned(PackSlot(NumValue(1))))
	wantThrown(t, vm, err, "getter boom")

	// Without return() the loop closes with the stop value.
	if step, err := ForOfStep(stop, vm, recordFrame(vm, ObjValue(plainObj(vm)), UndefValue(), phaseStep), InputReturned(PackSlot(NumValue(1)))); err != nil || step.Val.Num != 3 {
		t.Fatalf("expected close without return, got %+v %v", step, err)
	}

	// A non-callable return() fails a normal close but is ignored while throwing.
	it = plainObj(vm)
	vm.DefineFlags(it, vm.Names.Return, NumValue(1), 0)
	_, err = ForOfStep(stop, vm, recordFrame(vm, ObjValue(it), UndefValue(), phaseStep), InputReturned(PackSlot(NumValue(1))))
	wantThrown(t, vm, err, "Iterator return must be a function.")
	_, err = ForOfStep(stop, vm, recordFrame(vm, ObjValue(it), UndefValue(), phaseBody), InputThrew(vm.StrVal("body")))
	wantThrown(t, vm, err, "body")
}

func TestEntryReadErrors(t *testing.T) {
	vm := NewVM(nil, Limits{}, nil)
	_, _ = vm.EnterNative(NativeFillCollection, plainObj(vm), UndefValue(), []Value{UndefValue(), NumValue(0), UndefValue()})
	fr := NewFrame(vm.NativeFrames[0].Base)

	// Nullish entries cannot be read.
	if _, err := EntryGet(vm, fr, UndefValue(), 0, 1); err == nil {
		t.Fatalf("expected EntryGet error on undefined")
	}
	if _, err := ReadEntry(vm, fr, NullValue(), 0); err == nil {
		t.Fatalf("expected ReadEntry error on null")
	}

	// A throwing "1" getter fails the second read; a program "1" getter pauses it.
	entry := plainObj(vm)
	vm.DefineFlags(entry, vm.Atoms.Intern("0"), NumValue(1), 0)
	vm.DefineAccessorHalf(entry, vm.Atoms.Intern("1"), false, throwingGetter(vm), true)
	if _, err := ReadEntry(vm, fr, ObjValue(entry), 0); err == nil {
		t.Fatalf("expected value getter error")
	}
	entry = plainObj(vm)
	vm.DefineFlags(entry, vm.Atoms.Intern("0"), NumValue(1), 0)
	vm.DefineAccessorHalf(entry, vm.Atoms.Intern("1"), false, ObjValue(newPlainClosure(vm, "get 1")), true)
	if res, err := ReadEntry(vm, fr, ObjValue(entry), 0); err != nil || !res.Pending {
		t.Fatalf("expected pending value getter, got %+v %v", res, err)
	}

	// With no getter active, EntryRead returns the saved key and the value.
	fr.SetIndex(vm, 1, 0)
	fr.Set(vm, 2, vm.StrVal("k"))
	if idx, ok := EntryGetter(vm, fr, 0); ok || idx != 0 {
		t.Fatalf("expected no active getter")
	}
	if res, err := EntryRead(vm, fr, NumValue(5), 0); err != nil || vm.Text(res.Key.Str) != "k" || res.Val.Num != 5 {
		t.Fatalf("unexpected EntryRead %+v %v", res, err)
	}

	// Strings are entries too.
	if res, err := ReadEntry(vm, fr, vm.StrVal("ab"), 0); err != nil || vm.Text(res.Key.Str) != "a" || vm.Text(res.Val.Str) != "b" {
		t.Fatalf("unexpected string entry %+v %v", res, err)
	}
}

func TestCallListEdges(t *testing.T) {
	vm := NewVM(nil, Limits{}, nil)
	cb := ObjValue(newPlainClosure(vm, "cb"))

	// Arity zero calls once per entry with no arguments.
	_, _ = EnterCallList(vm, plainObj(vm), cb, UndefValue(), 0, []Value{NumValue(1), NumValue(2)}, NumValue(7))
	base := vm.NativeFrames[0].Base
	if step, err := StepOp(vm, NativeCallList, 0, base, InputStart()); err != nil || step.Kind != StepKindCall || step.Argc != 0 {
		t.Fatalf("expected zero-arity call, got %+v %v", step, err)
	}

	// A throwing callback ends the list with its error.
	_, err := StepOp(vm, NativeCallList, 0, base, InputThrew(vm.StrVal("cb threw")))
	wantThrown(t, vm, err, "cb threw")

	// An empty list finishes immediately.
	_, _ = EnterCallList(vm, plainObj(vm), cb, UndefValue(), 2, nil, NumValue(8))
	if step, err := StepFrame(vm, InputStart()); err != nil || step.Kind != StepKindDone || step.Val.Num != 8 {
		t.Fatalf("expected immediate finish, got %+v %v", step, err)
	}
}

// TestIsBuiltinIteratorOutOfRange verifies out-of-range heap IDs are not treated as built-in iterators.
func TestIsBuiltinIteratorOutOfRange(t *testing.T) {
	vm := NewVM(nil, Limits{}, nil)
	if isBuiltinIterator(vm, ID(len(vm.Heap)+10)) {
		t.Fatalf("expected out-of-range ID to return false")
	}
}
