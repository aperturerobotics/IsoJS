package host

import (
	"errors"
	"math"
	"math/big"
	"strings"
	"testing"
)

// newTestVM returns a fresh VM with no limits.
func newTestVM() *VM { return NewVM(nil, Limits{}, nil) }

// pin keeps id reachable as a root.
func pin(vm *VM, id ID) { vm.Pinned = append(vm.Pinned, ObjValue(id)) }

func TestBitSetEdges(t *testing.T) {
	for _, n := range []int{0, 1, 63, 64, 65, 128, 129} {
		b := NewBitSet(n)
		if b.Len() != n {
			t.Fatalf("len %d: got %d", n, b.Len())
		}
		// Every in-range bit starts clear, inserts once, then reads set.
		for i := 0; i < n; i++ {
			if b.Get(i) {
				t.Fatalf("len %d: bit %d set before insert", n, i)
			}
			if !b.Insert(i) || b.Insert(i) || !b.Get(i) {
				t.Fatalf("len %d: insert of bit %d", n, i)
			}
		}
		// Out-of-range bits, including the padding of the last word, never insert.
		for _, i := range []int{-1, n, n + 1, ((n + 63) / 64) * 64, ((n+63)/64)*64 + 64} {
			if b.Get(i) || b.Insert(i) {
				t.Fatalf("len %d: out-of-range bit %d accepted", n, i)
			}
		}
	}
}

func TestHeapMeterPacing(t *testing.T) {
	limit := uint64(1600)
	m := &HeapMeter{Limit: &limit}
	if !m.Due() {
		t.Fatal("a meter with no measurement is due")
	}
	live := uint64(1500)
	m.Live = &live
	// Due once the debt could pass the limit, but not below a sixteenth of it.
	m.Debt = 99
	if m.Due() {
		t.Fatal("debt below the hysteresis is not due")
	}
	m.Debt = 100
	if !m.Due() {
		t.Fatal("debt reaching limit/16 and the headroom is due")
	}
	live = 100
	m.Debt = 1499
	if m.Due() {
		t.Fatal("debt below the headroom is not due")
	}
	m.Debt = 1500
	if !m.Due() {
		t.Fatal("debt reaching the headroom is due")
	}
	if (&HeapMeter{}).Due() {
		t.Fatal("a meter without a limit is never due")
	}

	// At waits: a sixteenth of the last measurement.
	w := &HeapMeter{}
	if !w.DueAtWait() {
		t.Fatal("unmeasured meter is due at a wait")
	}
	l := uint64(320)
	w.Live = &l
	w.Debt = 19
	if w.DueAtWait() {
		t.Fatal("below live/16 is not due at a wait")
	}
	w.Debt = 20
	if !w.DueAtWait() {
		t.Fatal("live/16 is due at a wait")
	}
	zero := uint64(0)
	w.Live, w.Debt = &zero, 0
	if w.DueAtWait() {
		t.Fatal("no debt is never due at a wait")
	}
}

func TestHeapMeterTruncate(t *testing.T) {
	m := &HeapMeter{Objects: 10, Strings: 5}
	m.OnHeapTruncate(12, 8)
	if m.Debt != 2*ObjectBytes || m.Objects != 8 {
		t.Fatalf("heap truncate: debt %d objects %d", m.Debt, m.Objects)
	}
	m.OnHeapTruncate(4, 3)
	if m.Debt != 2*ObjectBytes || m.Objects != 3 {
		t.Fatalf("shrink below the mark charges nothing: debt %d", m.Debt)
	}
	m.OnStringsTruncate(9, 2)
	if m.Debt != 2*ObjectBytes+4*StringBytes || m.Strings != 2 {
		t.Fatalf("strings truncate: debt %d strings %d", m.Debt, m.Strings)
	}
}

func TestEnterRestoreHeapLimit(t *testing.T) {
	vm := newTestVM()
	small := uint64(1 << 20)

	// No meter: a temporary one is attached and dropped.
	saved := vm.EnterHeapLimit(&small)
	if saved.Kind != SavedHeapMeterWasNone || vm.HeapMeter == nil || *vm.HeapMeter.Limit != small {
		t.Fatalf("enter without meter: %+v", saved)
	}
	vm.RestoreHeapLimit(saved)
	if vm.HeapMeter != nil {
		t.Fatal("restore drops the temporary meter")
	}

	// The same limit changes nothing.
	vm.Limits.MaxHeapBytes = small
	vm.StartHeapMeter(false, false)
	if s := vm.EnterHeapLimit(&small); s.Kind != SavedHeapMeterUnchanged {
		t.Fatalf("same limit: %+v", s)
	}

	// Lifting the limit of a meter that does not measure at waits pauses it.
	meter := vm.HeapMeter
	saved = vm.EnterHeapLimit(nil)
	if saved.Kind != SavedHeapMeterPaused || vm.HeapMeter != nil {
		t.Fatalf("pause: %+v", saved)
	}
	vm.RestoreHeapLimit(saved)
	if vm.HeapMeter != meter || meter.Live != nil {
		t.Fatal("restore puts the paused meter back, measuring next")
	}

	// Changing the limit: tightening below the estimate forces a measurement.
	live := uint64(1000)
	meter.Live = &live
	tight := uint64(500)
	saved = vm.EnterHeapLimit(&tight)
	if saved.Kind != SavedHeapMeterLimit || *meter.Limit != tight || meter.Live != nil {
		t.Fatalf("tighten: %+v", saved)
	}
	vm.RestoreHeapLimit(saved)
	if *meter.Limit != small {
		t.Fatalf("restore limit: %d", *meter.Limit)
	}
}

func TestHeapAdmitAndStorageZeroed(t *testing.T) {
	vm := newTestVM()
	if !vm.HeapAdmit(1 << 30) {
		t.Fatal("no meter admits everything")
	}
	vm.Limits.MaxHeapBytes = 1000
	vm.StartHeapMeter(false, false)
	if !vm.HeapAdmit(900) {
		t.Fatal("fits under the limit")
	}
	buf, err := StorageZeroed(vm, 16)
	if err != nil || len(buf) != 16 {
		t.Fatalf("StorageZeroed: %v %d", err, len(buf))
	}
	if vm.HeapAdmit(1001) || vm.Fatal == nil || vm.Fatal.Kind != DiagHeapLimit || !vm.StopRequested {
		t.Fatalf("over the limit is refused: %+v", vm.Fatal)
	}
	if !strings.Contains(vm.Fatal.Message, "1000 bytes") {
		t.Fatalf("message: %q", vm.Fatal.Message)
	}
	if _, err := StorageZeroed(vm, 1); err == nil {
		t.Fatal("after a fatal error storage is refused")
	}

	// Garbage does not count against admission once measured.
	vm2 := newTestVM()
	vm2.Limits.MaxHeapBytes = 1000
	vm2.StartHeapMeter(false, false)
	for i := 0; i < 20; i++ {
		vm2.NewObject()
	}
	vm2.heapCharge(0)
	if !vm2.HeapAdmit(500) || vm2.Fatal != nil {
		t.Fatal("unreachable objects do not block admission")
	}
}

func TestPushLogLineAndTakeLogs(t *testing.T) {
	vm := newTestVM()
	vm.Limits.MaxOutputBytes = 10
	vm.Limits.MaxHeapBytes = 1 << 20
	vm.StartHeapMeter(false, false)
	vm.PushLogLine("abcd") // 5 bytes
	vm.PushLogLine("efg")  // 4 bytes, 9 kept
	vm.PushLogLine("hi")   // would be 12: dropped
	vm.PushLogLine("")     // dropped after a drop
	if vm.LogBytes != 9 || vm.HeapMeter.Debt != 9 {
		t.Fatalf("log bytes %d debt %d", vm.LogBytes, vm.HeapMeter.Debt)
	}
	if got := Measure(vm); got != 9 {
		t.Fatalf("kept lines count in Measure: %d", got)
	}
	logs, dropped := vm.TakeLogs()
	if len(logs) != 2 || logs[1] != "efg" || dropped != 2 || vm.LogBytes != 0 || len(vm.Logs) != 0 {
		t.Fatalf("TakeLogs: %v %d", logs, dropped)
	}
	vm.Logs = []string{"xy", "z"}
	vm.RecountLogs()
	if vm.LogBytes != 5 {
		t.Fatalf("RecountLogs: %d", vm.LogBytes)
	}
}

func TestHeapPointMeasuresWhenDue(t *testing.T) {
	vm := newTestVM()
	vm.Limits.MaxHeapBytes = 16 * ObjectBytes
	vm.StartHeapMeter(false, false)
	for i := 0; i < 20; i++ {
		pin(vm, vm.NewObject())
	}
	vm.HeapPoint(0)
	if vm.Fatal == nil || vm.HeapBytes != 20*ObjectBytes {
		t.Fatalf("over the limit at a safe point: %+v %d", vm.Fatal, vm.HeapBytes)
	}
}

func TestMeasureFreshAndGarbage(t *testing.T) {
	vm := newTestVM()
	if got := Measure(vm); got != 0 {
		t.Fatalf("fresh runtime counts nothing: %d", got)
	}
	// Unreachable objects and strings never count.
	garbage := vm.NewObject()
	vm.DefineProp(garbage, vm.Atoms.Intern("junk"), vm.NewString("garbage"), PropDefault)
	if got := Measure(vm); got != 0 {
		t.Fatalf("garbage counted: %d", got)
	}
	// A reachable object with one new key and one string.
	id := vm.NewObject()
	vm.DefineProp(id, vm.Atoms.Intern("abc"), vm.NewString("hi"), PropDefault)
	pin(vm, id)
	want := ObjectBytes + PropertyBytes + (StringBytes + 2*3) + (StringBytes + 2*2)
	if got := Measure(vm); got != want {
		t.Fatalf("object: got %d want %d", got, want)
	}
}

func TestMeasureArraysAndFunctions(t *testing.T) {
	vm := newTestVM()
	arr := vm.NewArray([]Value{NumValue(1), NumValue(2), NumValue(3)})
	pin(vm, arr)
	if got := Measure(vm); got != ObjectBytes+3*ElementBytes {
		t.Fatalf("array: %d", got)
	}

	// A function's name and length are part of it.
	vm2 := newTestVM()
	fn := vm2.NewNative("someFunctionName", 2, nil)
	pin(vm2, fn)
	if got := Measure(vm2); got != ObjectBytes {
		t.Fatalf("function: %d", got)
	}

	// The program body's function object counts nothing.
	vm3 := newTestVM()
	body := &FuncProto{IsProgram: true}
	vm3.Protos = []*FuncProto{body}
	o := NewObj(KindFunction, vm3.Realm.FunctionProto)
	o.Closure = &Closure{Proto: body}
	pin(vm3, vm3.Alloc(o))
	if got := Measure(vm3); got != 0 {
		t.Fatalf("program body: %d", got)
	}
}

func TestMeasureErrorStackIsPartOfError(t *testing.T) {
	vm := newTestVM()
	id := vm.Alloc(NewObj(KindError, vm.Realm.ErrorProto))
	vm.AddStack(id, "\n    at main.js:1:1")
	pin(vm, id)
	if got := Measure(vm); got != ObjectBytes+PropertyBytes {
		t.Fatalf("error with stack: %d", got)
	}
}

func TestMeasureWeakMapChain(t *testing.T) {
	build := func(pinKey bool) (*VM, uint64) {
		vm := newTestVM()
		k1, k2, v := vm.NewObject(), vm.NewObject(), vm.NewObject()
		wm := NewObj(KindWeakMap, vm.Realm.ObjectProto)
		// k2's entry comes first, so its value waits until k1's entry reaches k2.
		wm.Entries = []MapEntry{{Key: ObjValue(k2), Value: ObjValue(v)}, {Key: ObjValue(k1), Value: ObjValue(k2)}}
		pin(vm, vm.Alloc(wm))
		if pinKey {
			pin(vm, k1)
		}
		return vm, Measure(vm)
	}
	if _, got := build(true); got != 4*ObjectBytes+2*EntryBytes {
		t.Fatalf("chained ephemerons: %d", got)
	}
	if _, got := build(false); got != ObjectBytes {
		t.Fatalf("dead keys: %d", got)
	}
}

func TestMeasureWeakSet(t *testing.T) {
	vm := newTestVM()
	live, dead := vm.NewObject(), vm.NewObject()
	ws := NewObj(KindWeakSet, vm.Realm.ObjectProto)
	ws.Entries = []MapEntry{{Key: ObjValue(live)}, {Key: ObjValue(dead)}}
	pin(vm, vm.Alloc(ws))
	pin(vm, live)
	if got := Measure(vm); got != 2*ObjectBytes+EntryBytes {
		t.Fatalf("weak set: %d", got)
	}
}

func TestMeasureBigInts(t *testing.T) {
	vm := newTestVM()
	small := vm.NewBigInt(big.NewInt(12345))
	wide := vm.NewBigInt(new(big.Int).Lsh(big.NewInt(1), 199)) // 200 bits
	arr := vm.NewArray([]Value{small, wide, wide})
	pin(vm, arr)
	want := ObjectBytes + 3*ElementBytes + BigIntBytes + 25
	if got := Measure(vm); got != want {
		t.Fatalf("bigints: got %d want %d", got, want)
	}
	if BigIntByteSize(&BigNum{Int: new(big.Int).Lsh(big.NewInt(1), 127)}) != 0 {
		t.Fatal("128 bits are inline")
	}
	if BigIntByteSize(&BigNum{Int: new(big.Int).Lsh(big.NewInt(1), 128)}) != BigIntBytes+17 {
		t.Fatal("129 bits count their bytes")
	}
	if BigIntByteSize(nil) != 0 {
		t.Fatal("nil BigInt")
	}
}

func TestMeasureSharedArrayBuffer(t *testing.T) {
	vm := newTestVM()
	store := &ArrayBuffer{Data: make([]byte, 100), MaxLen: -1}
	bo := NewObj(KindArrayBuffer, vm.Realm.ObjectProto)
	bo.Buffer = store
	buf := vm.Alloc(bo)
	for i := 0; i < 2; i++ {
		view := NewObj(KindTypedArray, vm.Realm.ObjectProto)
		view.View = &TypedArray{Buffer: buf, Elem: ElemUint8, Length: 100}
		pin(vm, vm.Alloc(view))
	}
	// Another ArrayBuffer sharing the same storage.
	other := NewObj(KindArrayBuffer, vm.Realm.ObjectProto)
	other.Buffer = store
	pin(vm, vm.Alloc(other))
	if got := Measure(vm); got != 4*ObjectBytes+100 {
		t.Fatalf("shared storage: %d", got)
	}
}

func TestMeasureLazyBuiltins(t *testing.T) {
	vm := newTestVM()
	var lazy ID
	vm.MakingBuiltins(func(vm *VM) {
		lazy = vm.NewObject()
		vm.DefineProp(lazy, vm.Atoms.Intern("lazyKey"), vm.NewString("builtin text"), PropDefault)
		vm.Globals[vm.Atoms.Intern("LazyGlobal")] = ObjValue(lazy)
	})
	if got := Measure(vm); got != 0 {
		t.Fatalf("lazy built-ins count nothing: %d", got)
	}
	// What the program stores on a built-in counts.
	stored := vm.NewObject()
	vm.DefineProp(lazy, vm.Atoms.Intern("lazyKey"), ObjValue(stored), PropDefault)
	if got := Measure(vm); got != ObjectBytes {
		t.Fatalf("object stored on a built-in: %d", got)
	}
}

func TestSaturatingArithmeticAndLimits(t *testing.T) {
	if saturatingAdd(math.MaxUint64, 1) != math.MaxUint64 || saturatingAdd(math.MaxUint64-1, 1) != math.MaxUint64 || saturatingAdd(2, 3) != 5 {
		t.Fatal("saturatingAdd")
	}
	if saturatingSub(1, 2) != 0 || saturatingSub(5, 3) != 2 || saturatingSub(0, math.MaxUint64) != 0 {
		t.Fatal("saturatingSub")
	}
	if copyLimit(nil) != nil {
		t.Fatal("copyLimit(nil)")
	}
	vm := newTestVM()
	if vm.heapLimit() != nil {
		t.Fatal("no heap limit")
	}
	vm.StartHeapMeter(false, false)
	if vm.HeapMeter != nil {
		t.Fatal("no limit and no waits: no meter")
	}
	// An overflowing estimate is over any limit.
	limit := uint64(100)
	live := uint64(math.MaxUint64 - 1)
	m := &HeapMeter{Limit: &limit, Live: &live, Debt: 10}
	if !m.overEstimate(0) {
		t.Fatal("saturated estimate is over")
	}
	if !m.Due() {
		t.Fatal("live past the limit: the hysteresis alone decides")
	}
}

func TestChargeElementsAndProps(t *testing.T) {
	vm := newTestVM()
	vm.ChargeElements(3) // no meter: nothing to charge
	vm.ChargeProps(vm.NewObject(), 0)

	vm.Limits.MaxHeapBytes = 1 << 20
	vm.StartHeapMeter(false, false)
	m := vm.HeapMeter
	vm.ChargeElements(3)
	if m.Debt != 3*ElementBytes {
		t.Fatalf("elements: %d", m.Debt)
	}
	vm.ChargeElements(0)
	vm.ChargeElements(-5)
	if m.Debt != 3*ElementBytes {
		t.Fatalf("non-positive elements charge nothing: %d", m.Debt)
	}

	id := vm.NewObject()
	for _, k := range []string{"a", "b", "c"} {
		vm.DefineProp(id, vm.Atoms.Intern(k), NumValue(1), PropDefault)
	}
	vm.ChargeProps(id, 1)
	want := 3*ElementBytes + 2*PropertyBytes
	if m.Debt != want {
		t.Fatalf("props added: %d want %d", m.Debt, want)
	}
	vm.ChargeProps(id, 5)
	vm.ChargeProps(id, 3)
	vm.ChargeProps(ID(1<<30), 0)
	vm.ChargeProps(NoID, 0)
	if m.Debt != want {
		t.Fatalf("no growth or no object charges nothing: %d", m.Debt)
	}
	vm.ChargeHeap(math.MaxUint64)
	if m.Debt != math.MaxUint64 {
		t.Fatalf("debt saturates: %d", m.Debt)
	}
}

func TestHeapBodyEnd(t *testing.T) {
	vm := newTestVM()
	vm.Limits.MaxHeapBytes = 1 << 20
	vm.StartHeapMeter(false, false)
	pin(vm, vm.NewObject())
	v := vm.NewObject() // reachable only as the body's result
	stack := len(vm.Stack)
	vm.HeapBodyEnd(ObjValue(v))
	if vm.HeapBytes != 2*ObjectBytes {
		t.Fatalf("result kept reachable while measuring: %d", vm.HeapBytes)
	}
	if len(vm.Stack) != stack {
		t.Fatalf("stack restored: %d", len(vm.Stack))
	}
	if m := vm.HeapMeter; m.Live == nil || *m.Live != 2*ObjectBytes || m.Debt != 0 || vm.Fatal != nil {
		t.Fatalf("meter after: %+v", m)
	}
	if Measure(vm) != ObjectBytes {
		t.Fatal("the result is not a root afterwards")
	}

	// Over the limit, the run fails.
	over := newTestVM()
	over.Limits.MaxHeapBytes = ObjectBytes
	over.StartHeapMeter(false, false)
	arr := over.NewArray([]Value{NumValue(1), NumValue(2)})
	over.HeapBodyEnd(ObjValue(arr))
	if over.Fatal == nil || over.Fatal.Kind != DiagHeapLimit || !over.StopRequested {
		t.Fatalf("over: %+v", over.Fatal)
	}
	// A failed run is not measured again.
	over.HeapBytes = 7
	over.HeapBodyEnd(ObjValue(arr))
	if over.HeapBytes != 7 {
		t.Fatal("fatal skips the measurement")
	}

	// Without a limit nothing is measured.
	for _, waits := range []bool{false, true} {
		free := newTestVM()
		free.StartHeapMeter(false, waits)
		free.HeapBodyEnd(ObjValue(free.NewObject()))
		if free.HeapBytes != 0 {
			t.Fatalf("no limit (waits %v): %d", waits, free.HeapBytes)
		}
	}
}

func TestHeapWait(t *testing.T) {
	waiting := func() *VM {
		vm := newTestVM()
		vm.StartHeapMeter(false, true)
		pin(vm, vm.NewObject())
		return vm
	}
	vm := waiting()
	vm.HeapWait()
	if vm.HeapBytes != ObjectBytes || vm.HeapMeter.Debt != 0 || *vm.HeapMeter.Live != ObjectBytes {
		t.Fatalf("measured at a wait: %d %+v", vm.HeapBytes, vm.HeapMeter)
	}
	// Nothing allocated since: not due.
	vm.HeapBytes = 999
	vm.HeapWait()
	if vm.HeapBytes != 999 {
		t.Fatal("no debt is not due")
	}
	// A restored run measures at its first wait.
	restored := newTestVM()
	restored.StartHeapMeter(true, true)
	pin(restored, restored.NewObject())
	restored.HeapWait()
	if restored.HeapBytes != ObjectBytes {
		t.Fatalf("restored: %d", restored.HeapBytes)
	}

	skips := map[string]func(vm *VM){
		"finished":  func(vm *VM) { vm.Finished = true },
		"replaying": func(vm *VM) { vm.Replaying = true },
		"fatal":     func(vm *VM) { vm.Fatal = &Diagnostic{Kind: DiagTimeout} },
		"no waits":  func(vm *VM) { vm.HeapMeter.Waits = false },
		"no meter":  func(vm *VM) { vm.HeapMeter = nil },
	}
	for name, skip := range skips {
		vm := waiting()
		skip(vm)
		vm.HeapWait()
		if vm.HeapBytes != 0 {
			t.Errorf("%s: measured %d", name, vm.HeapBytes)
		}
	}
}

func TestHeapFinal(t *testing.T) {
	vm := newTestVM()
	vm.Limits.MaxHeapBytes = 1 << 20
	vm.StartHeapMeter(false, false)
	pin(vm, vm.NewObject())
	vm.HeapFinal()
	if vm.HeapBytes != ObjectBytes || vm.Fatal != nil {
		t.Fatalf("final: %d %+v", vm.HeapBytes, vm.Fatal)
	}

	over := newTestVM()
	over.Limits.MaxHeapBytes = ObjectBytes / 2
	over.StartHeapMeter(false, false)
	pin(over, over.NewObject())
	over.HeapFinal()
	if over.Fatal == nil || over.Fatal.Kind != DiagHeapLimit {
		t.Fatalf("final over: %+v", over.Fatal)
	}
	over.HeapBytes = 1
	over.HeapFinal()
	if over.HeapBytes != 1 {
		t.Fatal("fatal skips the final measurement")
	}

	free := newTestVM()
	free.StartHeapMeter(false, true)
	pin(free, free.NewObject())
	free.HeapFinal()
	if free.HeapBytes != 0 {
		t.Fatal("no limit: no final measurement")
	}
}

func TestHeapEnterEnd(t *testing.T) {
	// No meter or a failed run: nothing happens.
	vm := newTestVM()
	vm.HeapEnterEnd()
	vm.Limits.MaxHeapBytes = 1 << 20
	vm.StartHeapMeter(true, false)
	vm.Fatal = &Diagnostic{Kind: DiagTimeout}
	vm.HeapEnterEnd()
	if vm.HeapBytes != 0 || vm.HeapMeter.Live != nil {
		t.Fatal("fatal skips")
	}

	// Due: a restored run measures.
	due := newTestVM()
	due.Limits.MaxHeapBytes = 1 << 20
	due.StartHeapMeter(true, false)
	pin(due, due.NewObject())
	due.HeapEnterEnd()
	if due.HeapBytes != ObjectBytes || due.HeapMeter.Live == nil {
		t.Fatalf("due: %d", due.HeapBytes)
	}

	// Not due, but the estimate could pass the limit.
	est := newTestVM()
	pin(est, est.NewObject())
	est.Limits.MaxHeapBytes = 1600
	est.StartHeapMeter(false, false)
	live := uint64(1590)
	est.HeapMeter.Live, est.HeapMeter.Debt = &live, 50
	if est.HeapMeter.Due() {
		t.Fatal("setup: not due")
	}
	est.HeapEnterEnd()
	if est.HeapBytes != ObjectBytes || *est.HeapMeter.Live != ObjectBytes || est.Fatal != nil {
		t.Fatalf("over estimate: %d", est.HeapBytes)
	}

	// Otherwise it measures as at a wait.
	wait := func(debt uint64) *VM {
		vm := newTestVM()
		pin(vm, vm.NewObject())
		vm.Limits.MaxHeapBytes = 1 << 20
		vm.StartHeapMeter(false, true)
		l := uint64(1000)
		vm.HeapMeter.Live, vm.HeapMeter.Debt = &l, debt
		vm.HeapEnterEnd()
		return vm
	}
	if w := wait(100); w.HeapBytes != ObjectBytes {
		t.Fatalf("wait due: %d", w.HeapBytes)
	}
	if w := wait(10); w.HeapBytes != 0 || w.HeapMeter.Debt != 10 {
		t.Fatalf("wait not due: %d", w.HeapBytes)
	}

	// Without a limit, only waits measure.
	free := newTestVM()
	free.StartHeapMeter(false, true)
	pin(free, free.NewObject())
	free.HeapEnterEnd()
	if free.HeapBytes != ObjectBytes {
		t.Fatalf("no limit: %d", free.HeapBytes)
	}
}

func TestStorageZeroedEdges(t *testing.T) {
	vm := newTestVM()
	vm.Limits.MaxHeapBytes = 1000
	vm.StartHeapMeter(false, false)
	buf, err := StorageZeroed(vm, 100)
	if err != nil || len(buf) != 100 {
		t.Fatalf("admitted: %v %d", err, len(buf))
	}
	for _, b := range buf {
		if b != 0 {
			t.Fatal("storage is zeroed")
		}
	}
	if buf, err := StorageZeroed(vm, 0); err != nil || len(buf) != 0 {
		t.Fatalf("empty: %v", err)
	}

	_, err = StorageZeroed(vm, 2000)
	var d *Diagnostic
	if !errors.As(err, &d) || d != vm.Fatal || d.Kind != DiagHeapLimit {
		t.Fatalf("refused: %v", err)
	}

	for _, n := range []int{-1, maxStorageBytes + 1} {
		bad := newTestVM()
		_, err := StorageZeroed(bad, n)
		if !errors.As(err, &d) || d.Kind != DiagInternal || bad.Fatal != d || !bad.StopRequested {
			t.Fatalf("size %d: %v", n, err)
		}
		if !strings.Contains(d.Message, "cannot allocate") {
			t.Fatalf("message: %q", d.Message)
		}
	}
}

func TestMeasureClosureCells(t *testing.T) {
	vm := newTestVM()
	inCell, this, home, fields := vm.NewObject(), vm.NewObject(), vm.NewObject(), vm.NewObject()
	vm.Cells = []Value{ObjValue(inCell), NumValue(1), ObjValue(vm.NewObject())}
	proto := &FuncProto{}
	vm.Protos = []*FuncProto{{IsProgram: true}, proto}
	fn := NewObj(KindFunction, vm.Realm.FunctionProto)
	// The same cell twice counts once; cell 2 is not captured.
	fn.Closure = &Closure{Proto: proto, Upvals: []uint32{0, 0, 1}, This: ObjValue(this), Home: ObjValue(home), Fields: ObjValue(fields)}
	pin(vm, vm.Alloc(fn))
	if got := Measure(vm); got != 5*ObjectBytes {
		t.Fatalf("closure: %d", got)
	}
}

func TestMeasureFramesAndStack(t *testing.T) {
	vm := newTestVM()
	callee, this, slot := vm.NewNative("f", 0, nil), vm.NewObject(), vm.NewObject()
	vm.Frames = []Frame{
		{Kind: FrameCode, Callee: callee, This: ObjValue(this)},
		{Kind: FrameNative, Callee: NoID, This: vm.NewString("ab")},
	}
	vm.Stack = []Value{ObjValue(slot), NumValue(1)}
	want := 3*ObjectBytes + StringBytes + 2*2
	if got := Measure(vm); got != want {
		t.Fatalf("frames: %d want %d", got, want)
	}
}

func TestMeasureCoroutinesAndGenerators(t *testing.T) {
	vm := newTestVM()
	p, callee, this, slot := vm.NewPromise(), vm.NewNative("c", 0, nil), vm.NewObject(), vm.NewObject()
	deadPromise, deadSlot := vm.NewPromise(), vm.NewObject()
	vm.Coroutines = []Coroutine{
		{Promise: p, Async: true, Saved: &SavedCoroutine{
			Frames: []Frame{{Kind: FrameAsync, Callee: callee, This: ObjValue(this)}, {Kind: FrameAsync, Callee: NoID}},
			Stack:  []Value{ObjValue(slot), NumValue(2)},
		}},
		{Promise: NoID, Running: true},
		{Promise: deadPromise, Done: true, Saved: &SavedCoroutine{Stack: []Value{ObjValue(deadSlot)}}},
	}
	if got := Measure(vm); got != 4*ObjectBytes {
		t.Fatalf("active coroutines: %d", got)
	}

	// A generator reaches its coroutine even once it is done.
	gen := NewObj(KindGenerator, vm.Realm.ObjectProto)
	gen.Coroutine = 2
	pin(vm, vm.Alloc(gen))
	if got := Measure(vm); got != 7*ObjectBytes {
		t.Fatalf("generator: %d", got)
	}
	// One whose coroutine is out of range reaches nothing more.
	stray := NewObj(KindGenerator, vm.Realm.ObjectProto)
	stray.Coroutine = 99
	pin(vm, vm.Alloc(stray))
	if got := Measure(vm); got != 8*ObjectBytes {
		t.Fatalf("stray generator: %d", got)
	}
}

func TestMeasureBoundFunction(t *testing.T) {
	vm := newTestVM()
	target, this, arg := vm.NewNative("t", 0, nil), vm.NewObject(), vm.NewObject()
	b := NewObj(KindBound, vm.Realm.FunctionProto)
	b.Bound = &BoundFn{Target: target, This: ObjValue(this), Args: []Value{ObjValue(arg), vm.NewString("xyz")}}
	id := vm.Alloc(b)
	vm.DefineProp(id, vm.Names.Name, vm.NewString("bound t"), PropConfigurable)
	vm.DefineProp(id, vm.Names.Length, NumValue(0), PropConfigurable)
	pin(vm, id)
	want := 4*ObjectBytes + StringBytes + 2*3
	if got := Measure(vm); got != want {
		t.Fatalf("bound: %d want %d", got, want)
	}
}

func TestMeasurePromiseReactions(t *testing.T) {
	vm := newTestVM()
	p, result, onF, onR, derived := vm.NewPromise(), vm.NewObject(), vm.NewObject(), vm.NewObject(), vm.NewPromise()
	pr := vm.GetObj(p).Promise
	pr.Result = ObjValue(result)
	pr.Reactions = []Reaction{
		{Kind: ReactionThen, OnFulfilled: ObjValue(onF), OnRejected: ObjValue(onR), Derived: derived},
		{Kind: ReactionAwait, Derived: NoID},
	}
	pin(vm, p)
	if got := Measure(vm); got != 5*ObjectBytes {
		t.Fatalf("promise: %d", got)
	}
}

func TestMeasureProxyAndNamespace(t *testing.T) {
	vm := newTestVM()
	target, handler := vm.NewObject(), vm.NewObject()
	px := NewObj(KindProxy, NoID)
	px.Proxy = &ProxyData{Target: target, Handler: handler}
	pin(vm, vm.Alloc(px))
	if got := Measure(vm); got != 3*ObjectBytes {
		t.Fatalf("proxy: %d", got)
	}

	// Export names interned by the run count once; the runtime's and symbols count nothing.
	vm2 := newTestVM()
	ns := NewObj(KindNamespace, NoID)
	alpha := vm2.Atoms.Intern("alpha")
	ns.Namespace = &NamespaceData{Path: "mod", Exports: []Atom{alpha, vm2.Atoms.Intern("beta"), alpha, vm2.Names.Name, SymIterator}}
	pin(vm2, vm2.Alloc(ns))
	want := ObjectBytes + (StringBytes + 2*5) + (StringBytes + 2*4)
	if got := Measure(vm2); got != want {
		t.Fatalf("namespace: %d want %d", got, want)
	}
}

func TestMeasureViewsReachBuffer(t *testing.T) {
	vm := newTestVM()
	bo := NewObj(KindArrayBuffer, vm.Realm.ObjectProto)
	bo.Buffer = &ArrayBuffer{Data: make([]byte, 8), MaxLen: -1}
	buf := vm.Alloc(bo)
	ta := NewObj(KindTypedArray, vm.Realm.ObjectProto)
	ta.View = &TypedArray{Buffer: buf, Elem: ElemFloat64, Length: 1}
	dv := NewObj(KindDataView, vm.Realm.ObjectProto)
	dv.View = &TypedArray{Buffer: buf, Offset: 2, Length: 4}
	pin(vm, vm.Alloc(ta))
	pin(vm, vm.Alloc(dv))
	if got := Measure(vm); got != 3*ObjectBytes+8 {
		t.Fatalf("views: %d", got)
	}
}

func TestMeasureAccessorProperty(t *testing.T) {
	vm := newTestVM()
	obj, getter, setter := vm.NewObject(), vm.NewNative("get", 0, nil), vm.NewObject()
	vm.DefineAccessor(obj, vm.Atoms.Intern("acc"), ObjValue(getter), ObjValue(setter), PropDefault)
	pin(vm, obj)
	want := ObjectBytes + PropertyBytes + (StringBytes + 2*3) + 2*ObjectBytes
	if got := Measure(vm); got != want {
		t.Fatalf("accessor: %d want %d", got, want)
	}
}

func TestMeasureJobsLastThrownAndGlobals(t *testing.T) {
	vm := newTestVM()
	value, onF, onR, derived, thrown := vm.NewObject(), vm.NewObject(), vm.NewObject(), vm.NewPromise(), vm.NewObject()
	vm.Jobs = []Job{
		{Value: ObjValue(value), Reaction: Reaction{OnFulfilled: ObjValue(onF), OnRejected: ObjValue(onR), Derived: derived}},
		{Reaction: Reaction{Kind: ReactionCallback, Derived: NoID}},
	}
	vm.LastThrown = &Thrown{Value: ObjValue(thrown)}
	if got := Measure(vm); got != 5*ObjectBytes {
		t.Fatalf("jobs and last thrown: %d", got)
	}
	// A global the run named counts its key.
	vm.Globals[vm.Atoms.Intern("myGlobal")] = NumValue(1)
	if got := Measure(vm); got != 5*ObjectBytes+StringBytes+2*8 {
		t.Fatalf("global key: %d", got)
	}
}

func TestHeapNilMeterHelpers(t *testing.T) {
	vm := newTestVM()
	pin(vm, vm.NewObject())
	vm.setMeterLimit(nil)
	vm.heapCharge(5)
	vm.heapMeasure()
	if vm.HeapMeter != nil || vm.HeapBytes != ObjectBytes {
		t.Fatalf("no meter: %d", vm.HeapBytes)
	}

	// Measuring past the limit inside admission refuses it.
	over := newTestVM()
	over.Limits.MaxHeapBytes = ObjectBytes
	over.StartHeapMeter(true, false)
	pin(over, over.NewObject())
	pin(over, over.NewObject())
	if over.HeapAdmit(1) || over.Fatal == nil || over.Fatal.Kind != DiagHeapLimit {
		t.Fatalf("admit over: %+v", over.Fatal)
	}
}

func TestMeasureMiscPayloads(t *testing.T) {
	vm := newTestVM()
	// A native's closed-over data.
	data := vm.NewObject()
	fn := vm.NewNative("withData", 0, nil)
	vm.GetObj(fn).Native.Data = []Value{ObjValue(data)}
	// A function's own properties besides name and length count.
	vm.DefineProp(fn, vm.Names.Prototype, ObjValue(vm.NewObject()), PropWritable)
	pin(vm, fn)
	want := ObjectBytes + PropertyBytes + 2*ObjectBytes
	if got := Measure(vm); got != want {
		t.Fatalf("native: %d want %d", got, want)
	}

	// Map entries count and reach their keys and values.
	vm2 := newTestVM()
	m := NewObj(KindMap, vm2.Realm.ObjectProto)
	m.Entries = []MapEntry{{Key: ObjValue(vm2.NewObject()), Value: ObjValue(vm2.NewObject())}, {Key: NumValue(1), Value: NumValue(2)}}
	pin(vm2, vm2.Alloc(m))
	if got := Measure(vm2); got != 3*ObjectBytes+2*EntryBytes {
		t.Fatalf("map: %d", got)
	}

	// A WeakMap entry with a primitive key is always live.
	vm3 := newTestVM()
	wm := NewObj(KindWeakMap, vm3.Realm.ObjectProto)
	wm.Entries = []MapEntry{{Key: vm3.NewString("k"), Value: ObjValue(vm3.NewObject())}}
	pin(vm3, vm3.Alloc(wm))
	if got := Measure(vm3); got != 2*ObjectBytes+EntryBytes+StringBytes+2 {
		t.Fatalf("weak map primitive key: %d", got)
	}
}
