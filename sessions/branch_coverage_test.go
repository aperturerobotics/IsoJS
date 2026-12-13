package sessions

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// bcThrower allocates a native function that throws an Error with msg and counts its calls.
func bcThrower(vm *VM, msg string, calls *int) Value {
	return tstNative(vm, "throws", func(v *VM, _ Value, _ []Value) (Value, *Value) {
		if calls != nil {
			*calls++
		}
		e := v.MakeError(v.ErrorProto, msg)
		return ValueUndef(), &e
	}).v
}

func TestCallDirectPreservesThrownValue(t *testing.T) {
	// Verify CallDirect preserves thrown JS Error and primitive values without extra allocation.
	vm := NewVM(Limits{})
	thrown := vm.MakeError(vm.TypeErrorProto, "typed boom")
	res, errVal := CallDirect(vm, func(_ *HostCtx, _ Args) (Val, error) {
		return Num(1), &ThrownError{Val: ValOf(thrown)}
	}, ValueUndef(), nil, "thrower")
	if errVal == nil || *errVal != thrown {
		t.Fatalf("expected the exact thrown value to be preserved, got %+v", errVal)
	}
	if res != ValueUndef() || vm.Host.SyncDepth != 0 || vm.Host.NextCallID != 1 {
		t.Fatalf("unexpected result/accounting: res=%+v depth=%d calls=%d", res, vm.Host.SyncDepth, vm.Host.NextCallID)
	}

	// Wrapped ThrownErrors carrying primitives are unwrapped, not converted into Error objects.
	before := len(vm.Heap.Objs)
	_, errVal = CallDirect(vm, func(_ *HostCtx, _ Args) (Val, error) {
		return Val{}, fmt.Errorf("ctx: %w", &ThrownError{Val: Num(9)})
	}, ValueUndef(), nil, "")
	if errVal == nil || errVal.Kind != KindNum || errVal.Num != 9 {
		t.Fatalf("expected thrown primitive 9, got %+v", errVal)
	}
	if len(vm.Heap.Objs) != before || vm.Host.NextCallID != 1 {
		t.Fatalf("thrown primitive must not allocate an Error or count an unlabeled call: objs %d->%d calls=%d", before, len(vm.Heap.Objs), vm.Host.NextCallID)
	}
}

func TestEvalModuleOnFatalSessionsSkipsCompilation(t *testing.T) {
	// Verify EvalModule returns the sticky fatal error without invoking the compiler.
	rt := NewRuntime()
	sess, out := rt.StartSession(Code{Source: "RETURN_NUM: 1"}, ProgramOptions{Metadata: map[string]string{"k": "v"}})
	if out.Err != nil {
		t.Fatalf("unexpected startup error: %+v", out)
	}
	fatal := &Diagnostic{Kind: DiagnosticMemoryLimit, Message: "oom"}
	sess.program.sessionVM().Fatal = fatal
	compiled := 0
	rt.Compiler = func(string, string, int) (*CompiledModule, *Diagnostic) {
		compiled++
		return &CompiledModule{Name: "never"}, nil
	}
	res := sess.EvalModule("RETURN_NUM: 2", "x.js")
	if res.Err != fatal || res.Value != nil || res.Metadata["k"] != "v" || compiled != 0 {
		t.Fatalf("expected sticky fatal without compiling, got %+v compiled=%d", res, compiled)
	}

	live := startLive(t, ProgramOptions{Metadata: map[string]string{"k": "live"}})
	live.vm().Fatal = fatal
	live.program.rt.Compiler = rt.Compiler
	res = live.EvalModule("RETURN_NUM: 2", "x.js")
	if res.Err != fatal || res.Value != nil || res.Metadata["k"] != "live" || compiled != 0 {
		t.Fatalf("expected live sticky fatal without compiling, got %+v compiled=%d", res, compiled)
	}
}

func TestSessionCallExportGetterAndReadErrors(t *testing.T) {
	// Verify Session.Call surfaces errors thrown by export getters and HostItems read hooks.
	getterCalls, hookCalls := 0, 0
	mod := &CompiledModule{
		Name: "exports.js",
		Entry: func(vm *VM) (Value, *Value) {
			// Exports is a HostItems object so that missing keys hit a throwing get hook.
			id := vm.Alloc(Obj{Kind: ObjHostItems})
			vm.Heap.Objs[id].HostHooks[0] = bcThrower(vm, "hook boom", &hookCalls)
			vm.Heap.Objs[id].Props = append(vm.Heap.Objs[id].Props, Prop{
				Key:    vm.Atoms.Intern("bad"),
				Flags:  PropEnumerable | PropConfigurable | PropAccessor,
				Getter: bcThrower(vm, "getter boom", &getterCalls),
			})
			return ValueObj(id), nil
		},
	}
	sess, out := NewRuntime().StartSession(Code{Module: mod}, ProgramOptions{})
	if out.Err != nil {
		t.Fatalf("unexpected startup error: %+v", out)
	}

	res := sess.Call("bad", nil)
	if res.Err == nil || res.Err.Kind != DiagnosticRuntimeError || !strings.Contains(res.Err.Message, "getter boom") {
		t.Fatalf("expected getter error, got %+v", res)
	}
	if strings.Contains(res.Err.Message, "no function") || getterCalls != 1 || hookCalls != 0 {
		t.Fatalf("getter error must be returned directly: %+v getter=%d hook=%d", res.Err, getterCalls, hookCalls)
	}

	res = sess.Call("missing", nil)
	if res.Err == nil || !strings.Contains(res.Err.Message, "hook boom") || strings.Contains(res.Err.Message, "no function") || hookCalls != 1 {
		t.Fatalf("expected export read error, got %+v hook=%d", res, hookCalls)
	}
	if sess.IsFatal() {
		t.Fatal("thrown export errors must not poison the session")
	}
}

func TestForEachOwnSlowPathSkipsNonEnumerableAndPropagatesReadErrors(t *testing.T) {
	vm := NewVM(Limits{})
	ctx := NewHostCtx(vm, nil)

	// A non-enumerable own property shadowing an array index is skipped.
	arr := vm.NewArray([]Value{ValueNum(1), ValueNum(2)})
	vm.Heap.Objs[arr.ID].Props = append(vm.Heap.Objs[arr.ID].Props, Prop{Key: vm.Atoms.Intern("0"), Flags: PropWritable})
	var seen []string
	if err := ctx.ForEachOwn(ValOf(arr), func(k string, v Val) error {
		n, _ := v.AsFloat64()
		seen = append(seen, fmt.Sprintf("%s=%v", k, n))
		return nil
	}); err != nil || strings.Join(seen, ",") != "1=2" {
		t.Fatalf("expected only 1=2, got %v err=%v", seen, err)
	}

	// A throwing getter aborts iteration with the thrown value.
	obj := vm.NewObject()
	vm.Heap.Objs[obj].Props = append(vm.Heap.Objs[obj].Props,
		Prop{Key: vm.Atoms.Intern("g"), Flags: PropEnumerable | PropAccessor, Getter: bcThrower(vm, "get fail", nil)},
		Prop{Key: vm.Atoms.Intern("after"), Flags: PropEnumerable, Val: ValueNum(1)},
	)
	called := 0
	err := ctx.ForEachOwn(ValOf(ValueObj(obj)), func(string, Val) error { called++; return nil })
	if got := tstThrownText(t, ctx, err); !strings.Contains(got, "get fail") || called != 0 {
		t.Fatalf("expected getter failure before callback, got %q called=%d", got, called)
	}

	// An OpRead failure (HostItems get hook) is surfaced as a *ThrownError.
	hi := vm.Alloc(Obj{Kind: ObjHostItems})
	vm.Heap.Objs[hi].HostHooks[0] = bcThrower(vm, "hook fail", nil)
	vm.Heap.Objs[hi].Props = append(vm.Heap.Objs[hi].Props,
		Prop{Key: vm.Atoms.Intern("a"), Flags: PropEnumerable, Val: ValueNum(1)},
		Prop{Key: vm.Atoms.Intern("b"), Flags: PropEnumerable, Val: ValueNum(2)},
	)
	var keys []string
	err = ctx.ForEachOwn(ValOf(ValueObj(hi)), func(k string, _ Val) error {
		keys = append(keys, k)
		vm.Heap.Objs[hi].Props = nil // "b" now falls through to the throwing get hook
		return nil
	})
	if got := tstThrownText(t, ctx, err); !strings.Contains(got, "hook fail") || strings.Join(keys, ",") != "a" {
		t.Fatalf("expected hook failure after a, got %q keys=%v", got, keys)
	}
}

func TestVMCallBranches(t *testing.T) {
	vm := NewVM(Limits{})
	calls := 0
	counter := tstNative(vm, "count", func(_ *VM, _ Value, _ []Value) (Value, *Value) {
		calls++
		return ValueNum(float64(calls)), nil
	}).v

	// Not callable.
	if _, errVal := vm.Call(ValueNum(1), ValueUndef(), nil); errVal == nil || !strings.Contains(FormatValReadonly(vm, *errVal), "not a function") {
		t.Fatalf("expected TypeError for non-callable, got %v", errVal)
	}

	// Fatal VMs refuse calls without counting steps.
	vm.Fatal = &Diagnostic{Kind: DiagnosticInterrupted, Message: "stop"}
	steps := vm.Host.Steps
	res, errVal := vm.Call(counter, ValueUndef(), nil)
	if errVal == nil || errVal.Kind != KindUndef || res.Kind != KindUndef || calls != 0 || vm.Host.Steps != steps {
		t.Fatalf("expected fatal refusal, got res=%+v err=%+v calls=%d", res, errVal, calls)
	}
	vm.Fatal = nil

	// MaxSteps: calls up to the limit succeed, the next one times out.
	limited := NewVM(Limits{MaxSteps: vtPtrU64(2)})
	lcalls := 0
	lfn := tstNative(limited, "f", func(_ *VM, _ Value, _ []Value) (Value, *Value) { lcalls++; return ValueNull(), nil }).v
	for i := 0; i < 2; i++ {
		if _, errVal := limited.Call(lfn, ValueUndef(), nil); errVal != nil || limited.Fatal != nil {
			t.Fatalf("call %d should be within the step limit", i)
		}
	}
	if _, errVal := limited.Call(lfn, ValueUndef(), nil); errVal == nil || errVal.Kind != KindUndef {
		t.Fatalf("expected step-limit refusal, got %+v", errVal)
	}
	if limited.Fatal == nil || limited.Fatal.Kind != DiagnosticTimeout || limited.Fatal.Message != "Step limit exceeded." || lcalls != 2 || limited.Host.Steps != 3 {
		t.Fatalf("expected timeout fatal after 2 calls, got %+v calls=%d steps=%d", limited.Fatal, lcalls, limited.Host.Steps)
	}

	// CalleeDirect dispatch through the host function table passes this/args and labels the call.
	var gotThis, gotArg float64
	vm.Host.Functions = append(vm.Host.Functions, FnEntry{
		Kind:  CalleeDirect,
		Label: "hostAdd",
		Direct: func(c *HostCtx, a Args) (Val, error) {
			gotThis, _ = a.This().AsFloat64()
			gotArg, _ = a.Get(0).AsFloat64()
			if c.vm.Host.SyncDepth != 1 {
				return Val{}, errors.New("expected watched sync call")
			}
			return Num(gotThis + gotArg), nil
		},
	}, FnEntry{Kind: CalleeKind(99)})
	fp := vm.FunctionProto
	direct := vm.Alloc(Obj{Proto: &fp, Kind: ObjNative, Native: &NativeData{FnIndex: 0}})
	nextID := vm.Host.NextCallID
	res, errVal = vm.Call(ValueObj(direct), ValueNum(10), []Value{ValueNum(5)})
	if errVal != nil || res.Kind != KindNum || res.Num != 15 || gotThis != 10 || gotArg != 5 || vm.Host.NextCallID != nextID+1 || vm.Host.SyncDepth != 0 {
		t.Fatalf("unexpected CalleeDirect result res=%+v err=%v", res, errVal)
	}

	// Fallbacks: unknown kind, out-of-range index, negative index, nil Native, closures without entries, bound.
	entry := &FuncProto{Entry: func(_ *VM, this Value, _ []Value) (Value, *Value) { return this, nil }}
	fallbacks := map[string]Obj{
		"unknownKind":   {Kind: ObjNative, Native: &NativeData{FnIndex: 1}},
		"indexTooLarge": {Kind: ObjNative, Native: &NativeData{FnIndex: 2}},
		"indexNegative": {Kind: ObjNative, Native: &NativeData{FnIndex: -1}},
		"nilNative":     {Kind: ObjNative},
		"nilClosure":    {Kind: ObjClosure},
		"nilProto":      {Kind: ObjClosure, Closure: &ClosureData{}},
		"nilEntry":      {Kind: ObjClosure, Closure: &ClosureData{Proto: &FuncProto{}}},
		"bound":         {Kind: ObjBound},
	}
	for name, o := range fallbacks {
		id := vm.Alloc(o)
		res, errVal := vm.Call(ValueObj(id), ValueNum(1), nil)
		if errVal != nil || res.Kind != KindUndef {
			t.Fatalf("%s: expected undefined fallback, got res=%+v err=%v", name, res, errVal)
		}
	}
	closure := vm.Alloc(Obj{Kind: ObjClosure, Closure: &ClosureData{Proto: entry}})
	if res, errVal := vm.Call(ValueObj(closure), ValueNum(7), nil); errVal != nil || res.Num != 7 {
		t.Fatalf("expected closure entry to run, got %+v %v", res, errVal)
	}
}

func TestGCMarksAllRoots(t *testing.T) {
	vm := NewVM(Limits{})
	fp := vm.FunctionProto

	exports := vm.NewObject()
	exportsVal := ValueObj(exports)
	vm.Session = &SessionState{Exports: &exportsVal}

	promise := vm.NewObject()
	reason := vm.NewObject()
	vm.Host.Unhandled = append(vm.Host.Unhandled,
		UnhandledRejection{Promise: promise, Reason: ValueObj(reason)},
		UnhandledRejection{Promise: ObjID(1 << 30), Reason: ValueNum(1)}, // out-of-range IDs are ignored
	)

	child := vm.NewObject()
	arr := vm.NewArray([]Value{ValueNum(1), ValueObj(child)})

	var hooks [3]ObjID
	var hookVals [3]Value
	for i := range hooks {
		hooks[i] = vm.Alloc(Obj{Proto: &fp, Kind: ObjNative, Native: &NativeData{FnIndex: -1}})
		hookVals[i] = ValueObj(hooks[i])
	}
	hostItems := vm.Alloc(Obj{Kind: ObjHostItems, HostHooks: hookVals})

	// HostHooks on a non-HostItems object are not traced.
	strayHook := vm.Alloc(Obj{Proto: &fp, Kind: ObjNative, Native: &NativeData{FnIndex: -1}})
	plain := vm.Alloc(Obj{Kind: ObjOrdinary, HostHooks: [3]Value{ValueObj(strayHook)}})

	vm.Globals = append(vm.Globals, arr, ValueObj(hostItems), ValueObj(plain))
	orphan := vm.NewObject()

	vm.GCCollectFull()
	for name, id := range map[string]ObjID{
		"exports": exports, "promise": promise, "reason": reason, "child": child,
		"array": ObjID(arr.ID), "hostItems": hostItems, "get": hooks[0], "set": hooks[1], "delete": hooks[2], "plain": plain,
	} {
		if vm.Heap.Objs[id].Freed {
			t.Errorf("%s should be reachable", name)
		}
	}
	if !vm.Heap.Objs[orphan].Freed || !vm.Heap.Objs[strayHook].Freed {
		t.Fatal("expected orphan and non-HostItems hook to be collected")
	}

	// Dropping the roots makes their objects collectable.
	vm.Session.Exports = nil
	vm.Host.Unhandled = nil
	vm.GCCollectFull()
	if !vm.Heap.Objs[exports].Freed || !vm.Heap.Objs[promise].Freed || !vm.Heap.Objs[reason].Freed {
		t.Fatal("expected unrooted exports and rejection objects to be collected")
	}
}

func TestGCStartAndBoundedStepping(t *testing.T) {
	vm := NewVM(Limits{})

	// GCStart is a no-op while a cycle is in progress.
	orphan := vm.NewObject()
	vm.Heap.Phase = GCSweep
	vm.Heap.SweepCursor = 3
	vm.Heap.Objs[orphan].Marked = true
	vm.GCStart()
	if vm.Heap.Phase != GCSweep || vm.Heap.SweepCursor != 3 || !vm.Heap.Objs[orphan].Marked || vm.Heap.Marking {
		t.Fatalf("GCStart must not restart an active cycle: %+v", vm.Heap)
	}
	vm.Heap.Phase = GCIdle
	vm.Heap.SweepCursor = 0

	// Idle and unknown phases report completion.
	if !vm.GCStepOne() || vm.Heap.Phase != GCIdle {
		t.Fatal("GCStepOne on idle heap should report done")
	}
	vm.Heap.Phase = GCPhase(200)
	if !vm.GCStepOne() || vm.Heap.Phase != GCIdle {
		t.Fatal("GCStepOne on unknown phase should reset to idle")
	}

	// GCStepBounded only starts a cycle once debt reaches the threshold.
	vm.Heap.Debt = gcDebtThreshold - 1
	vm.GCStepBounded()
	if vm.Heap.Phase != GCIdle || vm.Heap.Marking {
		t.Fatalf("expected no GC below threshold, phase=%v", vm.Heap.Phase)
	}
	vm.Heap.Debt = gcDebtThreshold
	vm.GCStepBounded()
	if vm.Heap.Phase != GCSweepWeak {
		t.Fatalf("expected GC start + one step at threshold, phase=%v", vm.Heap.Phase)
	}
	vm.GCStepBounded() // active cycles advance regardless of debt
	if vm.Heap.Phase != GCSweep {
		t.Fatalf("expected active cycle to advance, phase=%v", vm.Heap.Phase)
	}
	for !vm.GCStepOne() {
	}
	if vm.Heap.Debt != 0 || !vm.Heap.Objs[orphan].Freed {
		t.Fatalf("expected completed cycle to reset debt and free orphan: %+v", vm.Heap)
	}

	// GCLiveExit triggers only when enough was allocated since entry.
	vm.Heap.Debt = gcDebtThreshold
	vm.GCLiveExit(vm.Heap.Used - (gcDebtThreshold - 1))
	if vm.Heap.Phase != GCIdle {
		t.Fatal("GCLiveExit must not step below the allocation threshold")
	}
	vm.GCLiveExit(vm.Heap.Used - gcDebtThreshold)
	if vm.Heap.Phase != GCSweepWeak {
		t.Fatalf("GCLiveExit should step at the threshold, phase=%v", vm.Heap.Phase)
	}
}

func TestHeapAccountingConstants(t *testing.T) {
	vm := NewVM(Limits{})
	base := vm.MeasureHeapBytes()

	obj := vm.NewObject()
	vm.Heap.Objs[obj].Props = make([]Prop, 2)
	vm.Heap.Objs[obj].Items = make([]Value, 3)
	vtBytesObj(vm, ElemUint8, make([]byte, 10))
	freed := vm.NewObject()
	vm.Heap.Objs[freed].Props = make([]Prop, 4)
	vm.Heap.Objs[freed].Bytes = &BytesData{Buf: make([]byte, 100)}
	vm.Heap.Objs[freed].Freed = true

	want := base + (objHeaderBytes + 2*propSlotBytes + 3*elemSlotBytes) + (objHeaderBytes + 10)
	if got := vm.MeasureHeapBytes(); got != want || want-base != 64+64+48+64+10 {
		t.Fatalf("MeasureHeapBytes = %d, want %d", got, want)
	}

	// Table bytes follow the per-entry constants; nil modules are skipped.
	vm.Globals = append(vm.Globals, ValueNull(), ValueNull())
	vm.GlobalMap[vm.Atoms.Intern("g")] = ValueNull()
	vm.LoadedModules = append(vm.LoadedModules, nil)
	ab := vm.AllocatedBytes()
	wantTable := len(vm.Atoms.Bufs)*24 + len(vm.GlobalMap)*32 + len(vm.Globals)*16
	if ab.TableBytes != wantTable || ab.SharedBytes != 0 || ab.HeapBytes != int(want) {
		t.Fatalf("unexpected AllocatedBytes %+v, want table %d", ab, wantTable)
	}

	// Heap meter charges per object, property, and element.
	vm.HeapMeter = &HeapMeter{}
	id := vm.NewObject()
	if vm.HeapMeter.Charged != 64 {
		t.Fatalf("Alloc charged %d, want 64", vm.HeapMeter.Charged)
	}
	vm.Heap.Objs[id].Props = make([]Prop, 3)
	vm.ChargeProps(id, 1)
	vm.ChargeProps(ObjID(1<<30), 0) // out of range: no charge
	vm.ChargeElements(5)
	vm.ChargeElements(0)
	if vm.HeapMeter.Charged != 64+2*32+5*16 {
		t.Fatalf("unexpected charged bytes %d", vm.HeapMeter.Charged)
	}

	// Out-of-range IDs are doomed and never namespaces.
	if !vm.GCIsDoomed(ValueObj(ObjID(1<<30))) || vm.IsNamespace(ObjID(1<<30)) {
		t.Fatal("unexpected out-of-range handling")
	}
}
