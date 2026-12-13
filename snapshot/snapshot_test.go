package snapshot

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"
	"unsafe"
)

func TestToBytesAndFromBytesRoundTrip(t *testing.T) {
	// Capture a snapshot, serialize to bytes, and deserialize back cleanly.
	vm := NewVM(BareRunHost(), Limits{}, FreshStrings())
	prog := &Program{Protos: []*FuncProto{{Code: []Op{{Kind: OpReturn}}, NLocals: 1}}}
	snap, ref := CaptureSnapshot(vm, &Capture{Code: "1 + 1;", Program: prog})
	if ref != nil {
		t.Fatalf("unexpected refusal: %v", ref)
	}
	raw := ToBytes(snap)
	if len(raw) == 0 {
		t.Fatal("expected non-empty snapshot bytes")
	}

	// Deserialize and validate the round-tripped snapshot.
	restored, err := FromBytes(raw)
	if err != nil {
		t.Fatalf("FromBytes failed: %v", err)
	}
	if _, err := Header(restored); err != nil {
		t.Fatalf("Header failed on round-tripped snapshot: %v", err)
	}

	if _, err := FromBytes([]byte("{not json")); err == nil {
		t.Fatal("expected error for malformed JSON bytes")
	}
}

func TestBuildIDIsDeterministicAndContainsNoAddresses(t *testing.T) {
	// BuildID must match "<version>+<16-hex>" and remain identical across calls.
	id1 := BuildID()
	id2 := BuildID()
	if id1 != id2 {
		t.Fatalf("BuildID not deterministic: %q vs %q", id1, id2)
	}
	if !strings.HasPrefix(id1, PackageVersion+"+") {
		t.Fatalf("expected version prefix, got %q", id1)
	}
	suffix := strings.TrimPrefix(id1, PackageVersion+"+")
	if len(suffix) != 16 {
		t.Fatalf("expected 16-hex shape digest, got %q", suffix)
	}

	// Reordering built-in native functions must change vmShape.
	fresh1 := NewVM(BareRunHost(), Limits{}, FreshStrings())
	fresh2 := NewVM(BareRunHost(), Limits{}, FreshStrings())
	fresh2.NativeList[0], fresh2.NativeList[1] = fresh2.NativeList[1], fresh2.NativeList[0]
	if vmShape(fresh1) == vmShape(fresh2) {
		t.Fatal("expected native order change to alter vmShape")
	}
}

func TestBytecodeHashIgnoresEphemeralICSlots(t *testing.T) {
	// Two programs differing only in ephemeral IC slot operands must have identical hashes.
	p1 := &Program{
		Protos: []*FuncProto{{
			Code:    []Op{{Kind: OpGetProp, A: 7, IC: 1}, {Kind: OpGetPropLocal, A: (3 << 16) | 2, IC: 5}},
			NLocals: 2,
			Meta:    &ProtoMeta{Pos: []uint32{0, 4}},
		}},
		Consts: []Value{NumValue(42)},
	}
	p2 := &Program{
		Protos: []*FuncProto{{
			Code:    []Op{{Kind: OpGetProp, A: 7, IC: 99}, {Kind: OpGetPropLocal, A: (12 << 16) | 2, IC: 5}},
			NLocals: 2,
			Meta:    &ProtoMeta{Pos: []uint32{0, 4}},
		}},
		Consts: []Value{NumValue(42)},
	}
	pDiff := &Program{
		Protos: []*FuncProto{{
			Code:    []Op{{Kind: OpGetProp, A: 8, IC: 1}, {Kind: OpGetPropLocal, A: (3 << 16) | 2, IC: 5}},
			NLocals: 2,
			Meta:    &ProtoMeta{Pos: []uint32{0, 4}},
		}},
		Consts: []Value{NumValue(42)},
	}

	if BytecodeHash(p1) != BytecodeHash(p2) {
		t.Fatalf("IC slot change altered BytecodeHash: %s vs %s", BytecodeHash(p1), BytecodeHash(p2))
	}
	if BytecodeHash(p1) == BytecodeHash(pDiff) {
		t.Fatal("logical opcode change must alter BytecodeHash")
	}
}

func TestHostsIDWithSensitivity(t *testing.T) {
	// Verify HostsIDWith distinguishes hooks, durable functions, namespaces, scopes, and boot digests.
	plain := []GlobalBinding{{Name: "fn", Value: HostValue{Kind: HostValFunction, Fn: &HostFunction{Name: "fn"}}}}
	hooked := []GlobalBinding{{Name: "fn", Value: HostValue{Kind: HostValFunction, Fn: &HostFunction{Name: "fn", Snapshot: &SnapshotHooks{}}}}}
	durable := []GlobalBinding{{Name: "fn", Value: HostValue{Kind: HostValDurable, Durable: &DurableFunction{Name: "fn"}}}}
	ns := []GlobalBinding{{Name: "fn", Value: HostValue{Kind: HostValNamespace, Namespace: &Namespace{Name: "fn"}}}}

	idPlain := HostsIDWith(plain, nil, "")
	if idPlain == HostsIDWith(hooked, nil, "") {
		t.Fatal("snapshot hooks must alter HostsIDWith")
	}
	if idPlain == HostsIDWith(durable, nil, "") {
		t.Fatal("durable function must alter HostsIDWith")
	}
	if idPlain == HostsIDWith(ns, nil, "") {
		t.Fatal("namespace must alter HostsIDWith")
	}
	if idPlain == HostsIDWith(plain, []string{"scope:a"}, "") {
		t.Fatal("capability scope must alter HostsIDWith")
	}
	if idPlain == HostsIDWith(plain, nil, "0123456789abcdef") {
		t.Fatal("boot digest must alter HostsIDWith")
	}
}

func TestCaptureHeaderRestoreAndRestartCallsRoundTrip(t *testing.T) {
	// Set up a VM with mutated base object, new heap objects, stack, globals, inbox, metadata, and idempotent/durable calls.
	timeout := uint64(5000)
	maxSteps := uint64(10000)
	maxDepth := uint64(128)
	sliceMS := uint64(50)
	limits := Limits{
		TimeoutMS:     &timeout,
		MaxSteps:      &maxSteps,
		MaxValueDepth: &maxDepth,
		SliceMS:       &sliceMS,
		Clock:         ClockThreadCPU,
	}
	vm := NewVM(BareRunHost(), limits, FreshStrings())

	// Configure run metadata, line offset, step count, RNG, and logs.
	vm.Host.Run.ID = "run-42"
	vm.Host.Run.SetMetadata(Data{
		Kind:   DataObject,
		Object: []DataField{{Key: NewHostString("tenant"), Val: Data{Kind: DataString, Str: NewHostString("acme")}}},
	})
	vm.LineOffset = 3
	vm.StepsUsed = 777
	vm.RNG = 987654321
	vm.Logs = []string{"hello", "world"}

	// Mutate a base object and allocate a new array containing special IEEE-754 numbers.
	kMut := vm.Atoms.Intern("mutated")
	vm.Heap.Objs[0].SetProp(kMut, PropSlot{Value: BoolValue(true), Enumerable: true})
	arrObj := NewObj(&vm.Realm.ArrayProto, KindArray)
	arrObj.Array = []Value{
		NumValue(math.NaN()),
		NumValue(math.Inf(1)),
		NumValue(math.Inf(-1)),
		NumValue(math.Copysign(0, -1)),
	}
	arrID := vm.Heap.Alloc(arrObj)
	vm.GlobalMap[vm.Atoms.Intern("specials")] = ObjValue(arrID)

	// Queue an idempotent call and a started durable call to verify restart preservation.
	durablePayload := Data{Kind: DataString, Str: NewHostString("token-123")}
	vm.Host.Calls = []*InFlight{
		{Call: 2, Label: "fetch", Kind: CallIdempotent, Promise: arrID, Key: "k2", Args: []HostValue{HostStringVal("https://example.com")}},
		{Call: 1, Label: "sleep", Kind: CallDurable, Promise: arrID, DurableData: &durablePayload},
	}

	prog := &Program{Protos: []*FuncProto{{Code: []Op{{Kind: OpLoadConst, A: 0}, {Kind: OpReturn}}, NLocals: 2}}}
	vm.Protos = prog.Protos

	capCtx := &Capture{
		Code:       "const x: number = 1;",
		TypeScript: true,
		Program:    prog,
		Active:     1500 * time.Microsecond,
		Carried: Carried{
			Stretch:      300 * time.Microsecond,
			StretchTotal: 400 * time.Microsecond,
			Total:        2000 * time.Microsecond,
			Waited:       500 * time.Microsecond,
		},
	}
	snap, ref := CaptureSnapshot(vm, capCtx)
	if ref != nil {
		t.Fatalf("unexpected refusal: %v", ref)
	}

	// Round-trip through JSON bytes and validate Header.
	snap2, err := FromBytes(ToBytes(snap))
	if err != nil {
		t.Fatalf("FromBytes failed: %v", err)
	}
	hdr, err := Header(snap2)
	if err != nil {
		t.Fatalf("Header failed: %v", err)
	}
	if !hdr.TypeScript || hdr.LineOffset != 3 || hdr.RunID != "run-42" || hdr.Steps != 777 {
		t.Fatalf("unexpected Restored header fields: %+v", hdr)
	}
	if hdr.Active != 1500*time.Microsecond || hdr.Carried.Total != 2000*time.Microsecond {
		t.Fatalf("unexpected restored durations: active=%v carried=%+v", hdr.Active, hdr.Carried)
	}

	// Restore into a fresh VM and verify state and RestartCalls FIFO order.
	fresh := NewVM(BareRunHost(), hdr.Limits, FreshStrings())
	fresh.Protos = prog.Protos
	if err := Restore(fresh, snap2, BytecodeHash(prog)); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if fresh.RNG != 987654321 || len(fresh.Logs) != 2 || fresh.Logs[1] != "world" {
		t.Fatalf("restored VM state mismatch: rng=%d logs=%v", fresh.RNG, fresh.Logs)
	}
	restoredArr := fresh.Heap.Objs[arrID].Array
	if len(restoredArr) != 4 || !math.IsNaN(restoredArr[0].Num) || !math.IsInf(restoredArr[1].Num, 1) ||
		!math.IsInf(restoredArr[2].Num, -1) || !math.Signbit(restoredArr[3].Num) {
		t.Fatalf("special floats did not round-trip: %+v", restoredArr)
	}

	var restartedOrder []uint64
	fresh.Host.OnRestart = func(_ *VM, r Restart) {
		restartedOrder = append(restartedOrder, r.Call)
	}
	RestartCalls(fresh)
	if len(restartedOrder) != 2 || restartedOrder[0] != 1 || restartedOrder[1] != 2 {
		t.Fatalf("expected calls restarted in order [1 2], got %v", restartedOrder)
	}
}

func TestCaptureRefusesBlockingAndUnstartedDurableCalls(t *testing.T) {
	// Blocking calls, function-holding calls, and unstarted durable calls must refuse capture.
	vm := NewVM(BareRunHost(), Limits{}, FreshStrings())
	vm.Host.Calls = []*InFlight{
		{Call: 5, Label: "blockingOp", Kind: CallBlocking},
		{Call: 2, Label: "unstartedDurable", Kind: CallDurable, DurableData: nil},
		{Call: 3, Label: "idempotentWithFn", Kind: CallIdempotent, HoldsFunctions: true},
	}
	_, ref := CaptureSnapshot(vm, &Capture{Code: ""})
	if ref == nil || ref.Kind != RefusalRunning {
		t.Fatalf("expected RefusalRunning, got %v", ref)
	}
	if len(ref.Running) != 3 || ref.Running[0].Call != 2 || ref.Running[1].Call != 3 || ref.Running[2].Call != 5 {
		t.Fatalf("expected sorted running calls [2 3 5], got %+v", ref.Running)
	}
}

func TestHeaderAndRestoreRefuseTamperedOrMismatchedSnapshots(t *testing.T) {
	// Capture a valid snapshot and verify each integrity check rejects tampering.
	vm := NewVM(BareRunHost(), Limits{}, FreshStrings())
	prog := &Program{Protos: []*FuncProto{{Code: []Op{{Kind: OpReturn}}}}}
	snap, ref := CaptureSnapshot(vm, &Capture{Code: "1;", Program: prog})
	if ref != nil {
		t.Fatalf("unexpected refusal: %v", ref)
	}

	// Wrong bytecode hash on Restore.
	fresh := NewVM(BareRunHost(), Limits{}, FreshStrings())
	if err := Restore(fresh, snap, "deadbeefdeadbeef"); err == nil {
		t.Fatal("expected Restore to refuse mismatched bytecode hash")
	}

	// Tampered state hash on Header.
	tampered, _ := FromBytes(ToBytes(snap))
	tampered.Data["state"].(map[string]any)["rng"] = "999"
	if _, err := Header(tampered); err == nil || !strings.Contains(err.Error(), "state does not match its hash") {
		t.Fatalf("expected state hash mismatch error, got %v", err)
	}

	// Wrong build ID on Header.
	wrongBuild, _ := FromBytes(ToBytes(snap))
	wrongBuild.Data["header"].(map[string]any)["build"] = "0.0.0+0000000000000000"
	if _, err := Header(wrongBuild); err == nil || !strings.Contains(err.Error(), "another isojs build") {
		t.Fatalf("expected build mismatch error, got %v", err)
	}
}

func TestWeakCollectionWithNamespaceKeyRefusedOnRestore(t *testing.T) {
	// A WeakMap containing a Namespace object key must be rejected on Restore.
	vm := NewVM(BareRunHost(), Limits{}, FreshStrings())
	nsObj := NewObj(nil, KindNamespace)
	nsObj.NamespaceID = "ns:secret"
	nsID := vm.Heap.Alloc(nsObj)

	wmObj := NewObj(&vm.Realm.ObjectProto, KindWeakMap)
	wmObj.Map = &OrderedMap{
		Weak:    true,
		Entries: []OrderedEntry{{Key: ObjValue(nsID), Val: NumValue(1)}},
	}
	vm.Heap.Alloc(wmObj)

	prog := &Program{Protos: []*FuncProto{{Code: []Op{{Kind: OpReturn}}}}}
	snap, ref := CaptureSnapshot(vm, &Capture{Code: "", Program: prog})
	if ref != nil {
		t.Fatalf("unexpected refusal: %v", ref)
	}
	snap2, err := FromBytes(ToBytes(snap))
	if err != nil {
		t.Fatalf("FromBytes failed: %v", err)
	}
	fresh := NewVM(BareRunHost(), Limits{}, FreshStrings())
	if err := Restore(fresh, snap2, BytecodeHash(prog)); err == nil || !strings.Contains(err.Error(), "namespace key") {
		t.Fatalf("expected weak collection namespace key refusal, got %v", err)
	}
}

func TestLocatedErrorAndDeepDataRoundTripWithoutRecursion(t *testing.T) {
	// Verify LocatedHostError preserves class and message.
	savedErr := encodeHostValue(&HostValue{
		Kind: HostValLocated,
		Err:  &HostError{Name: NewHostString("RangeError"), Message: NewHostString("too big")},
	})
	gotErr, err := decodeHostValue(savedErr)
	if err != nil {
		t.Fatalf("decodeHostValue failed: %v", err)
	}
	if gotErr.Kind != HostValLocated || gotErr.Err.Name.String() != "RangeError" || gotErr.Err.Message.String() != "too big" {
		t.Fatalf("located error mismatch: %+v", gotErr)
	}

	// Verify Data nested 5000 levels deep encodes and decodes iteratively without stack overflow.
	const targetDepth = 5000
	d := Data{Kind: DataString, Str: NewHostString("leaf")}
	for range targetDepth {
		d = Data{Kind: DataArray, Array: []Data{d}}
	}

	// Encode and decode iteratively and verify depth and leaf value.
	encoded := encodeData(&d)
	decoded, err := decodeData(encoded)
	if err != nil {
		t.Fatalf("decodeData failed on deep structure: %v", err)
	}
	depth := 0
	cur := decoded
	for cur.Kind == DataArray && len(cur.Array) == 1 {
		depth++
		cur = cur.Array[0]
	}
	if depth != targetDepth || cur.Kind != DataString || cur.Str.String() != "leaf" {
		t.Fatalf("deep data mismatch: depth=%d leaf=%+v", depth, cur)
	}
}

// mustJSON decodes a JSON literal into the generic form produced by FromBytes.
func mustJSON(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("bad JSON literal %s: %v", s, err)
	}
	return v
}

// roundTrip serializes a snapshot to bytes and parses it back.
func roundTrip(t *testing.T, snap *Snapshot) *Snapshot {
	t.Helper()
	out, err := FromBytes(ToBytes(snap))
	if err != nil {
		t.Fatalf("FromBytes failed: %v", err)
	}
	return out
}

// sampleHostValues returns one HostValue of every kind, including edge-case payloads.
func sampleHostValues() []HostValue {
	cause := HostStringVal("root cause")
	leaf := HostNumber(2)
	return []HostValue{
		HostUndefined(),
		HostNull(),
		HostBool(true),
		HostNumber(math.Inf(-1)),
		HostStringVal("plain"),
		{Kind: HostValString, Str: NewHostStringUTF16([]uint16{0xd83d, 0x61})},
		{Kind: HostValArray, Array: []*HostValue{&leaf, nil, &leaf}},
		{Kind: HostValArray},
		{Kind: HostValObject, Object: []HostField{
			{Key: NewHostStringUTF16([]uint16{0xdc00}), Val: leaf},
			{Key: NewHostString("nested"), Val: HostValue{Kind: HostValObject}},
		}},
		{Kind: HostValMap, Map: []HostMapEntry{{Key: HostStringVal("k"), Val: leaf}}},
		{Kind: HostValMap},
		{Kind: HostValSet, Set: []HostValue{leaf, HostNull()}},
		{Kind: HostValSet},
		{Kind: HostValError, Err: &HostError{
			Name:    NewHostString("TypeError"),
			Message: NewHostString("bad"),
			Cause:   &cause,
			Fields:  []HostField{{Key: NewHostString("code"), Val: HostStringVal("E1")}},
		}},
		{Kind: HostValError},
		LocatedHostError("RangeError", "here"),
		{Kind: HostValFailure, Failure: &HostFailure{
			Kind:        "Limit",
			Message:     NewHostString("m"),
			Suggestions: []HostString{NewHostString("try"), NewHostStringUTF16([]uint16{0xd800})},
		}},
		{Kind: HostValDate, Num: 1.7e12},
		{Kind: HostValRegExp, RegExpSource: NewHostString("a+b"), RegExpFlags: "gi"},
		{Kind: HostValURL, URLHref: "https://example.com/"},
		{Kind: HostValSearchParams, Pairs: [][2]string{{"q", "1"}}},
		{Kind: HostValHeaders, Pairs: [][2]string{{"content-type", "text/plain"}}},
		{Kind: HostValBytes, Bytes: []byte{1, 2, 3}},
		{Kind: HostValBuffer, Bytes: []byte{4, 5}},
		{Kind: HostValTypedArray, TypedArr: &TypedArray{Kind: TypedInt16, Buf: NewSharedBytes([]byte{1, 2, 3, 4}), Offset: 2, Length: 2}},
		{Kind: HostValFunction, Fn: &HostFunction{Name: "cb", Length: 2}},
		{Kind: HostValDurable, Durable: &DurableFunction{Name: "d"}},
		{Kind: HostValNamespace, Namespace: &Namespace{Name: "ns"}},
		{Kind: HostValFunctionMarker},
		{Kind: HostValInterrupt},
		{Kind: HostValResponse},
	}
}

// richSnapshotVM builds a VM exercising every object kind, value kind, and execution table.
func richSnapshotVM() (*VM, *Program) {
	prog := &Program{Protos: []*FuncProto{
		{Code: []Op{{Kind: OpLoadConst}, {Kind: OpReturn}}, NLocals: 2, Meta: &ProtoMeta{Name: "main", Pos: []uint32{0, 1}}},
		{Code: []Op{{Kind: OpReturn}}, NLocals: 1},
	}}
	timeout, maxOut, maxHeap, slice, depth, steps := uint64(1000), uint64(2048), uint64(1<<20), uint64(25), uint64(64), uint64(5000)
	vm := NewVM(BareRunHost(), Limits{
		TimeoutMS:      &timeout,
		MaxOutputBytes: &maxOut,
		MaxHeapBytes:   &maxHeap,
		SliceMS:        &slice,
		MaxValueDepth:  &depth,
		MaxSteps:       &steps,
	}, FreshStrings())
	vm.Protos = prog.Protos

	// Strings, atoms, and a mutated built-in object.
	str := vm.Atoms.AddString("hello", false, false)
	vm.Atoms.AddString("builder", true, true)
	field := vm.Atoms.Intern("field")
	vm.Heap.Objs[vm.Realm.ObjectProto].SetProp(vm.Atoms.Intern("patched"), PropSlot{Value: BoolValue(true), Writable: true})

	// One heap object per kind with representative payloads.
	objProto := vm.Realm.ObjectProto
	alloc := func(kind ObjKind, fill func(o *Obj)) ID {
		o := NewObj(&objProto, kind)
		if fill != nil {
			fill(&o)
		}
		return vm.Heap.Alloc(o)
	}
	plainID := alloc(KindPlain, func(o *Obj) {
		o.SetProp(field, PropSlot{Value: StrValue(str), Enumerable: true, Writable: true})
	})
	arrID := alloc(KindArray, func(o *Obj) {
		o.Array = []Value{
			UndefValue(), NullValue(), BoolValue(true), NumValue(1.5), StrValue(str), ObjValue(plainID),
			SymValue(3), BigValue(0), UninitValue(), NumValue(math.NaN()), NumValue(math.Copysign(0, -1)),
		}
	})
	closureID := alloc(KindClosure, func(o *Obj) {
		o.Closure = &Closure{Proto: prog.Protos[1], Upvals: []uint32{0, 1}, This: ObjValue(plainID)}
	})
	alloc(KindClosure, func(o *Obj) { o.Closure = &Closure{Proto: &FuncProto{}, This: UndefValue()} })
	alloc(KindClosure, nil)
	alloc(KindNative, func(o *Obj) { o.NativeName = "Math.max" })
	alloc(KindMap, func(o *Obj) {
		o.Map = &OrderedMap{Entries: []OrderedEntry{{Key: StrValue(str), Val: NumValue(1)}}}
	})
	alloc(KindSet, func(o *Obj) { o.Map = &OrderedMap{Entries: []OrderedEntry{{Key: NumValue(1), Val: NumValue(1)}}} })
	alloc(KindWeakSet, func(o *Obj) {
		o.Map = &OrderedMap{Weak: true, Entries: []OrderedEntry{{Key: ObjValue(plainID), Val: BoolValue(true)}}}
	})
	alloc(KindRegExp, func(o *Obj) { o.RegExp = &RegExpData{Source: "a+", Flags: "g"} })
	alloc(KindDate, func(o *Obj) { o.DateMS = math.Inf(1) })
	alloc(KindURL, func(o *Obj) { o.URLHref = "https://example.com/a?b=c" })
	alloc(KindHeaders, func(o *Obj) { o.Headers = [][2]string{{"accept", "*/*"}} })
	alloc(KindTypedArray, nil)
	alloc(KindArrayBuffer, func(o *Obj) { o.ArrayBuf = []byte{0xde, 0xad} })
	alloc(KindError, func(o *Obj) { o.ErrorName, o.ErrorMsg = "TypeError", "boom" })
	alloc(KindPromise, nil)
	alloc(KindNamespace, func(o *Obj) { o.NamespaceID = "ns:fs" })
	alloc(KindHostFn, func(o *Obj) { o.HostFnIdx = 3 })
	alloc(KindBigIntObj, func(o *Obj) { o.BigIntHex = "1f" })

	// Execution tables.
	vm.Cells = []Slot{{Val: NumValue(7)}}
	vm.Stack = []Slot{{Val: ObjValue(arrID)}, {Val: UndefValue()}}
	vm.Frames = []*Frame{
		{Func: prog.Protos[0], PC: 1, Upvals: []uint32{0}, This: ObjValue(plainID)},
		nil,
		{Func: &FuncProto{}, PC: 2, Base: 1, This: UndefValue()},
	}
	vm.Handlers = []Handler{{FrameIdx: 0, CatchPC: 5, StackTop: 1}}
	vm.Globals = []Value{NumValue(1), StrValue(str)}
	vm.GlobalMap[field] = ObjValue(closureID)
	vm.Jobs = []Job{{Callee: ObjValue(closureID), This: UndefValue(), Args: []Value{NumValue(1)}}}
	result := sampleHostValues()[13]
	vm.Inbox = []InboxEntry{
		{Promise: 1, Settlement: Settlement{Kind: SettlementUndefined}},
		{Promise: 2, Settlement: Settlement{Kind: SettlementInterrupted}},
		{Promise: 3, Settlement: Settlement{Kind: SettlementFailure, Failure: &HostFailure{
			Kind: "Timeout", Message: NewHostString("slow"), Suggestions: []HostString{NewHostStringUTF16([]uint16{0xd800, 0x62})},
		}}},
		{Promise: 4, Settlement: Settlement{Kind: SettlementHost, Host: &Settled{Label: "fetch", Owner: "net", OK: true, Result: result}}},
		{Promise: 5, Settlement: Settlement{Kind: SettlementHost}},
		{Promise: 6, Settlement: Settlement{Kind: SettlementLost, LostMsg: "worker died"}},
		{Promise: 7, Settlement: Settlement{Kind: SettlementFailure}},
		{Promise: 8, Settlement: Settlement{Kind: SettlementKind(99)}},
	}
	vm.Coroutines = []Coroutine{
		{ID: 1, Saved: &SavedFrame{Frame: &Frame{Func: prog.Protos[1], PC: 2, This: NullValue()}, Stack: []Value{NumValue(9)}}},
		{ID: 2},
	}
	vm.Console = &ConsoleState{Counts: map[string]uint32{"default": 3}, Timers: map[string]float64{"t": 12.5, "nan": math.NaN()}, Indent: 2}
	vm.LazyBuiltins = []uint32{1, 4}
	vm.ArraysWalked = true
	exports := ObjValue(plainID)
	vm.Session = &SessionState{Exports: &exports}
	vm.LoadedCode = &LoadedCodeState{
		Sources: []*ModuleSource{
			{Name: "a.js", Code: "export const a = 1;"},
			{Name: "b.ts", Code: "export const b: number = 2;", TypeScript: true},
			{Name: "c.js", Code: "export {}", LineOffset: 5},
		},
		Loads: []uint32{0, 2},
	}
	vm.LineOffset = 2
	vm.StepsUsed = 99
	vm.RNG = 42
	vm.Logs = []string{"log"}

	// Host run metadata and suspendable in-flight calls.
	vm.Host.Run.ID = "run-rich"
	vm.Host.Run.SetMetadata(Data{Kind: DataArray, Array: []Data{{Kind: DataBool, Bool: true}, {Kind: DataNull}}})
	durable := Data{Kind: DataObject, Object: []DataField{{Key: NewHostString("cursor"), Val: Data{Kind: DataNumber, Num: 3}}}}
	vm.Host.Calls = []*InFlight{
		nil,
		{Call: 7, Label: "fetch", Kind: CallIdempotent, Promise: 4, Key: "k7", Args: sampleHostValues()},
		{Call: 3, Label: "sleep", Kind: CallDurable, Promise: 5, DurableData: &durable},
	}
	return vm, prog
}

// stateOf re-encodes vm's state (without host restarts) for structural comparison.
func stateOf(t *testing.T, vm *VM) map[string]any {
	t.Helper()
	protoIndex := make(map[uintptr]int)
	for i, p := range vm.Protos {
		protoIndex[uintptr(unsafe.Pointer(p))] = i
	}
	st, err := encodeVMState(vm, protoIndex)
	if err != nil {
		t.Fatalf("encodeVMState failed: %v", err)
	}
	delete(st, "host")
	return st
}

func TestRefusalErrorMessages(t *testing.T) {
	// Running refusals summarize the call count; other refusals report their message.
	running := &Refusal{Kind: RefusalRunning, Running: []RunningCall{{Call: 1}, {Call: 2}}}
	if got := running.Error(); got != "snapshot refused: 2 host call(s) still running" {
		t.Fatalf("unexpected running refusal text %q", got)
	}
	other := &Refusal{Kind: RefusalOther, Message: "cannot encode"}
	if other.Error() != "cannot encode" {
		t.Fatalf("unexpected other refusal text %q", other.Error())
	}
}

func TestNilAndEmptyGuards(t *testing.T) {
	// Serialization helpers tolerate nil or unserializable input.
	if ToBytes(nil) != nil || ToBytes(&Snapshot{}) != nil {
		t.Fatal("expected nil bytes for empty snapshots")
	}
	if ToBytes(&Snapshot{Data: map[string]any{"bad": math.NaN()}}) != nil {
		t.Fatal("expected nil bytes when JSON encoding fails")
	}
	if _, err := FromBytes([]byte("null")); err == nil || !strings.Contains(err.Error(), "expected a JSON object") {
		t.Fatalf("expected JSON object error, got %v", err)
	}
	if BaseOf(nil) != (Base{}) {
		t.Fatal("expected zero base for nil VM")
	}
	hostless := NewVM(BareRunHost(), Limits{}, FreshStrings())
	hostless.Host = nil
	if BaseOf(hostless).Functions != 0 {
		t.Fatal("expected zero host functions without a host")
	}
	if _, err := Header(nil); err == nil {
		t.Fatal("expected Header to reject nil snapshot")
	}
	if _, err := Header(&Snapshot{}); err == nil {
		t.Fatal("expected Header to reject empty snapshot")
	}
	if err := Restore(nil, &Snapshot{Data: map[string]any{}}, ""); err == nil {
		t.Fatal("expected Restore to reject nil VM")
	}
	if err := Restore(hostless, nil, ""); err == nil {
		t.Fatal("expected Restore to reject nil snapshot")
	}
	if _, ref := CaptureSnapshot(nil, &Capture{}); ref == nil || ref.Kind != RefusalOther {
		t.Fatalf("expected RefusalOther for nil VM, got %v", ref)
	}
	if _, ref := CaptureSnapshot(hostless, nil); ref == nil || ref.Kind != RefusalOther {
		t.Fatalf("expected RefusalOther for nil capture, got %v", ref)
	}

	// RestartCalls is a no-op without restarts and records restarts without an OnRestart hook.
	RestartCalls(nil)
	RestartCalls(hostless)
	vm := NewVM(BareRunHost(), Limits{}, FreshStrings())
	RestartCalls(vm)
	vm.Host.Restarts = []Restart{{Call: 1}, {Call: 2}}
	RestartCalls(vm)
	if len(vm.Host.Restarts) != 0 || len(vm.Host.Restarted) != 2 || vm.Host.Restarted[1].Call != 2 {
		t.Fatalf("expected restarts recorded in order, got %+v", vm.Host.Restarted)
	}

	// BytecodeHash tolerates nil programs, nil prototypes, and missing metadata.
	if BytecodeHash(nil) == BytecodeHash(&Program{Protos: []*FuncProto{nil, {Code: []Op{{Kind: OpSetProp}, {Kind: OpGetMethod}}}}}) {
		t.Fatal("expected nil program hash to differ from a non-empty program")
	}
}

func TestHostsIDWithNestedProperties(t *testing.T) {
	// Function and durable properties nested inside plain objects contribute to the digest.
	nested := func(propKind HostValueKind) []GlobalBinding {
		inner := HostValue{Kind: propKind, Namespace: &Namespace{Name: "x"}}
		return []GlobalBinding{{Name: "api", Value: HostValue{Kind: HostValObject, Object: []HostField{
			{Key: NewHostString("fn"), Val: HostValue{Kind: HostValFunction, Fn: &HostFunction{
				Properties: []HostField{{Key: NewHostString("inner"), Val: inner}},
			}}},
			{Key: NewHostString("durable"), Val: HostValue{Kind: HostValDurable, Durable: &DurableFunction{
				Properties: []HostField{{Key: NewHostString("inner"), Val: inner}},
			}}},
			{Key: NewHostString("plain"), Val: HostNumber(1)},
		}}}}
	}
	withNS := HostsIDWith(nested(HostValNamespace), nil, "")
	withNum := HostsIDWith(nested(HostValNumber), nil, "")
	if withNS == withNum {
		t.Fatal("nested property shapes must alter HostsIDWith")
	}
	if withNS != HostsIDWith(nested(HostValNamespace), nil, "") {
		t.Fatal("HostsIDWith must be deterministic")
	}
	bare := []GlobalBinding{
		{Name: "f", Value: HostValue{Kind: HostValFunction}},
		{Name: "d", Value: HostValue{Kind: HostValDurable}},
	}
	if HostsIDWith(bare, []string{"a", "b"}, "") == HostsIDWith(bare, []string{"ab"}, "") {
		t.Fatal("scope boundaries must be length-prefixed")
	}
}

func TestFullSnapshotRoundTripCoversAllState(t *testing.T) {
	// Capture a VM exercising every serialized table and object kind.
	vm, prog := richSnapshotVM()
	capCtx := &Capture{Code: "main();", Program: prog, Active: 3 * time.Millisecond, Carried: Carried{Stretch: time.Millisecond}}
	snap, ref := CaptureSnapshot(vm, capCtx)
	if ref != nil {
		t.Fatalf("unexpected refusal: %v", ref)
	}
	parsed := roundTrip(t, snap)

	// Header restores limits, budget, source, run id, and metadata.
	hdr, err := Header(parsed)
	if err != nil {
		t.Fatalf("Header failed: %v", err)
	}
	lim := hdr.Limits
	if *lim.TimeoutMS != 1000 || *lim.MaxOutputBytes != 2048 || *lim.MaxHeapBytes != 1<<20 || *lim.SliceMS != 25 ||
		*lim.MaxValueDepth != 64 || *lim.MaxSteps != 5000 || lim.Clock != ClockWall {
		t.Fatalf("limits did not round-trip: %+v", lim)
	}
	if hdr.Code != "main();" || hdr.TypeScript || hdr.LineOffset != 2 || hdr.Steps != 99 || !hdr.HasRunID || hdr.RunID != "run-rich" {
		t.Fatalf("unexpected header: %+v", hdr)
	}
	if hdr.Active != 3*time.Millisecond || hdr.Carried.Stretch != time.Millisecond {
		t.Fatalf("unexpected budget: active=%v carried=%+v", hdr.Active, hdr.Carried)
	}
	if hdr.Metadata.Kind != DataArray || len(hdr.Metadata.Array) != 2 || !hdr.Metadata.Array[0].Bool {
		t.Fatalf("unexpected metadata: %+v", hdr.Metadata)
	}
	if hdr.Hosts != HostsIDWith(nil, nil, "") {
		t.Fatalf("unexpected hosts digest %q", hdr.Hosts)
	}

	// Restore into a fresh VM and compare the complete re-encoded state.
	fresh := NewVM(BareRunHost(), hdr.Limits, FreshStrings())
	fresh.Protos = prog.Protos
	if err := Restore(fresh, parsed, BytecodeHash(prog)); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	want, got := stateOf(t, vm), stateOf(t, fresh)
	for key := range want {
		if !jsonEqual(want[key], got[key]) {
			t.Errorf("state %q did not round-trip:\n want %v\n  got %v", key, want[key], got[key])
		}
	}

	// Spot-check decoded structures beyond their wire form.
	var closure *Closure
	for _, o := range fresh.Heap.Objs {
		if o.Kind == KindClosure && o.Closure != nil && o.Closure.Proto == prog.Protos[1] {
			closure = o.Closure
		}
	}
	if closure == nil || closure.Proto != prog.Protos[1] || len(closure.Upvals) != 2 || closure.This.Kind != ValObj {
		t.Fatalf("closure did not round-trip: %+v", closure)
	}
	if len(fresh.Coroutines) != 2 || fresh.Coroutines[0].Saved.Frame.Func != prog.Protos[1] || fresh.Coroutines[1].Saved != nil {
		t.Fatalf("coroutines did not round-trip: %+v", fresh.Coroutines)
	}
	if fresh.Console == nil || fresh.Console.Counts["default"] != 3 || !math.IsNaN(fresh.Console.Timers["nan"]) || fresh.Console.Indent != 2 {
		t.Fatalf("console did not round-trip: %+v", fresh.Console)
	}
	if fresh.Session == nil || fresh.Session.Exports == nil || fresh.Session.Exports.Kind != ValObj {
		t.Fatalf("session did not round-trip: %+v", fresh.Session)
	}
	if lc := fresh.LoadedCode; lc == nil || len(lc.Sources) != 3 || !lc.Sources[1].TypeScript || lc.Sources[2].LineOffset != 5 || len(lc.Loads) != 2 {
		t.Fatalf("modules did not round-trip: %+v", fresh.LoadedCode)
	}
	fail := fresh.Inbox[2].Settlement
	if fail.Kind != SettlementFailure || fail.Failure.Kind != "Timeout" || len(fail.Failure.Suggestions[0].UTF16) != 2 {
		t.Fatalf("failure settlement did not round-trip: %+v", fail)
	}
	if lost := fresh.Inbox[5].Settlement; lost.Kind != SettlementLost || lost.LostMsg != "worker died" {
		t.Fatalf("lost settlement did not round-trip: %+v", lost)
	}

	// Host restarts preserve call order, durable payloads, and every host value kind.
	if len(fresh.Host.Restarts) != 2 || fresh.Host.Restarts[0].Call != 3 || fresh.Host.Restarts[1].Call != 7 {
		t.Fatalf("unexpected restarts: %+v", fresh.Host.Restarts)
	}
	if d := fresh.Host.Restarts[0].DurableData; d == nil || d.Kind != DataObject || d.Object[0].Val.Num != 3 {
		t.Fatalf("durable payload did not round-trip: %+v", d)
	}
	samples := sampleHostValues()
	args := fresh.Host.Restarts[1].Args
	if len(args) != len(samples) {
		t.Fatalf("expected %d args, got %d", len(samples), len(args))
	}
	for i := range samples {
		if !jsonEqual(encodeHostValue(&samples[i]), encodeHostValue(&args[i])) {
			t.Errorf("host value %d (kind %d) did not round-trip", i, samples[i].Kind)
		}
	}
	if args[6].Array[1] != nil || args[13].Err.Cause == nil || args[24].TypedArr.Kind != TypedInt16 {
		t.Fatal("array holes, error causes, or typed array kinds were lost")
	}

	// Restoring into a VM without a host creates one to hold the restarts.
	hostless := NewVM(BareRunHost(), Limits{}, FreshStrings())
	hostless.Protos = prog.Protos
	hostless.Host = nil
	if err := Restore(hostless, roundTrip(t, snap), BytecodeHash(prog)); err != nil || hostless.Host == nil || len(hostless.Host.Restarts) != 2 {
		t.Fatalf("expected restore to allocate a host, err=%v", err)
	}
}

func TestHeaderBudgetFallsBackToMilliseconds(t *testing.T) {
	// Without activeUs, the active budget is the larger of activeMs and stretchUs.
	vm := NewVM(BareRunHost(), Limits{}, FreshStrings())
	snap, _ := CaptureSnapshot(vm, &Capture{Code: "x"})
	parsed := roundTrip(t, snap)
	budget := parsed.Data["header"].(map[string]any)["budget"].(map[string]any)
	delete(budget, "activeUs")
	budget["activeMs"] = float64(2)
	budget["stretchUs"] = float64(5000)
	hdr, err := Header(parsed)
	if err != nil {
		t.Fatalf("Header failed: %v", err)
	}
	if hdr.Active != 5*time.Millisecond || hdr.HasRunID {
		t.Fatalf("expected 5ms active budget without run id, got %v (run id %v)", hdr.Active, hdr.HasRunID)
	}
	budget["stretchUs"] = float64(0)
	if hdr, _ = Header(parsed); hdr.Active != 2*time.Millisecond {
		t.Fatalf("expected 2ms active budget, got %v", hdr.Active)
	}
}

func TestBootImageSnapshotDiffsAgainstBootBaseline(t *testing.T) {
	// Build a boot image whose heap extends past a bare VM's built-ins.
	var exportID ID
	mod := CompiledModule{
		Name:    "boot.js",
		Code:    "export const cfg = {};",
		Program: &Program{Protos: []*FuncProto{{NLocals: 1}}},
		Execute: func(vm *VM) (Value, error) {
			for range 3 {
				vm.Heap.Alloc(NewObj(&vm.Realm.ObjectProto, KindPlain))
			}
			cfg := NewObj(&vm.Realm.ObjectProto, KindPlain)
			exportID = vm.Heap.Alloc(cfg)
			exp := NewObj(&vm.Realm.ObjectProto, KindPlain)
			exp.SetProp(vm.Atoms.Intern("cfg"), PropSlot{Value: ObjValue(exportID), Enumerable: true})
			vm.Cells = append(vm.Cells, Slot{Val: ObjValue(exportID)})
			return ObjValue(vm.Heap.Alloc(exp)), nil
		},
	}
	img, diag := BuildBootImage([]CompiledModule{mod})
	if diag != nil {
		t.Fatalf("unexpected diagnostic: %v", diag)
	}

	// Mutate only the exported boot object and capture.
	vm := img.NewVM(nil, Limits{})
	vm.Heap.Objs[exportID].SetProp(vm.Atoms.Intern("debug"), PropSlot{Value: BoolValue(true), Enumerable: true})
	vm.Cells = append(vm.Cells, Slot{Val: NumValue(5)})
	snap, ref := CaptureSnapshot(vm, &Capture{Code: "cfg.debug = true;"})
	if ref != nil {
		t.Fatalf("unexpected refusal: %v", ref)
	}
	st := snap.Data["state"].(map[string]any)
	changed := st["changed"].([]any)
	if len(changed) != 1 || changed[0].([]any)[0].(float64) != float64(exportID) {
		t.Fatalf("expected only the mutated boot object in changed, got %v", changed)
	}
	if _, ok := st["bootCells"]; !ok {
		t.Fatal("expected boot cells to be saved")
	}
	if hdr := snap.Data["header"].(map[string]any); hdr["hosts"] != HostsIDWith(nil, nil, img.Digest) {
		t.Fatal("expected boot digest folded into hosts id")
	}

	// Restore into a fresh boot clone and verify the mutation, cells, and shared sources.
	fresh := img.NewVM(nil, Limits{})
	if err := Restore(fresh, roundTrip(t, snap), BytecodeHash(nil)); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if _, ok := fresh.Heap.Objs[exportID].Props[fresh.Atoms.Intern("debug")]; !ok {
		t.Fatal("expected boot object mutation to be restored")
	}
	if len(fresh.Cells) != 2 || fresh.Cells[1].Val.Num != 5 {
		t.Fatalf("unexpected restored cells: %+v", fresh.Cells)
	}
	if fresh.LoadedCode == nil || fresh.LoadedCode.Sources[0] != img.LoadedSources[0] {
		t.Fatal("expected restored boot module source to remain shared with the boot image")
	}
}

func TestMetadataDeepAndNonUTF8UseFlatEncoding(t *testing.T) {
	// Metadata nested past the flat JSON depth is stored only in metadataData.
	deep := Data{Kind: DataString, Str: NewHostString("leaf")}
	for range flatMetadataDepth + 5 {
		deep = Data{Kind: DataObject, Object: []DataField{{Key: NewHostString("k"), Val: deep}}}
	}
	vm := NewVM(BareRunHost(), Limits{}, FreshStrings())
	vm.Host.Run.SetMetadata(deep)
	snap, _ := CaptureSnapshot(vm, &Capture{Code: ""})
	header := snap.Data["header"].(map[string]any)
	if header["metadata"] != nil || header["metadataData"] == nil {
		t.Fatalf("expected flat-only metadata, got metadata=%v", header["metadata"])
	}
	hdr, err := Header(roundTrip(t, snap))
	if err != nil {
		t.Fatalf("Header failed: %v", err)
	}
	depth := 0
	for cur := hdr.Metadata; cur.Kind == DataObject; cur = cur.Object[0].Val {
		depth++
	}
	if depth != flatMetadataDepth+5 {
		t.Fatalf("expected depth %d, got %d", flatMetadataDepth+5, depth)
	}

	// Shallow metadata with lone surrogates keeps both forms; the flat form is authoritative.
	odd := Data{Kind: DataObject, Object: []DataField{
		{Key: NewHostStringUTF16([]uint16{0xd800}), Val: Data{Kind: DataString, Str: NewHostStringUTF16([]uint16{0xdc00})}},
		{Key: NewHostString("list"), Val: Data{Kind: DataArray, Array: []Data{{Kind: DataFunctionMarker}, {Kind: DataArray}, {Kind: DataObject}}}},
	}}
	vm.Host.Run.SetMetadata(odd)
	snap, _ = CaptureSnapshot(vm, &Capture{Code: ""})
	header = snap.Data["header"].(map[string]any)
	if header["metadata"] == nil || header["metadataData"] == nil {
		t.Fatal("expected both metadata forms for non-UTF-8 metadata")
	}
	hdr, err = Header(roundTrip(t, snap))
	if err != nil {
		t.Fatalf("Header failed: %v", err)
	}
	if len(hdr.Metadata.Object) != 2 || hdr.Metadata.Object[0].Key.UTF16[0] != 0xd800 ||
		hdr.Metadata.Object[1].Val.Array[0].Kind != DataFunctionMarker {
		t.Fatalf("non-UTF-8 metadata did not round-trip: %+v", hdr.Metadata)
	}
}

func TestHeaderRejectsMalformedSnapshots(t *testing.T) {
	// Each mutation of a valid snapshot must be rejected by Header with a clear error.
	vm := NewVM(BareRunHost(), Limits{}, FreshStrings())
	vm.LineOffset = 1
	base, _ := CaptureSnapshot(vm, &Capture{Code: "1;", TypeScript: true})
	header := func(s *Snapshot) map[string]any { return s.Data["header"].(map[string]any) }
	source := func(s *Snapshot) map[string]any { return header(s)["source"].(map[string]any) }
	limits := func(s *Snapshot) map[string]any { return header(s)["limits"].(map[string]any) }
	cases := []struct {
		name   string
		mutate func(s *Snapshot)
		want   string
	}{
		{"unknown format", func(s *Snapshot) { s.Data["format"] = float64(Format + 1) }, "format is unknown"},
		{"non-numeric format", func(s *Snapshot) { s.Data["format"] = "4" }, "format is unknown"},
		{"missing header", func(s *Snapshot) { delete(s.Data, "header") }, "missing header"},
		{"missing source", func(s *Snapshot) { delete(header(s), "source") }, "missing source"},
		{"missing code", func(s *Snapshot) { source(s)["code"] = 1.0 }, "missing source code"},
		{"source hash mismatch", func(s *Snapshot) { source(s)["code"] = "2;" }, "does not match its hash"},
		{"bad typescript", func(s *Snapshot) { source(s)["typescript"] = "yes" }, "typescript flag is invalid"},
		{"negative lineOffset", func(s *Snapshot) { source(s)["lineOffset"] = -1.0 }, "lineOffset is invalid"},
		{"huge lineOffset", func(s *Snapshot) { source(s)["lineOffset"] = float64(1 << 33) }, "lineOffset is invalid"},
		{"missing state", func(s *Snapshot) { delete(s.Data, "state") }, "missing field"},
		{"missing limits", func(s *Snapshot) { delete(header(s), "limits") }, "missing limits"},
		{"missing budget", func(s *Snapshot) { delete(header(s), "budget") }, "missing budget"},
		{"missing hosts", func(s *Snapshot) { delete(header(s), "hosts") }, "missing hosts digest"},
		{"zero maxValueDepth", func(s *Snapshot) { limits(s)["maxValueDepth"] = 0.0 }, "value depth is out of range"},
		{"huge maxValueDepth", func(s *Snapshot) { limits(s)["maxValueDepth"] = float64(MaxValueDepthLimit + 1) }, "value depth is out of range"},
		{"bad metadataData", func(s *Snapshot) { header(s)["metadataData"] = []any{"hv"} }, "host value is malformed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := roundTrip(t, base)
			c.mutate(s)
			if _, err := Header(s); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("expected error containing %q, got %v", c.want, err)
			}
		})
	}

	// Lenient optional fields: unknown clocks and non-integer optional limits are ignored.
	s := roundTrip(t, base)
	limits(s)["clock"] = "lunar"
	limits(s)["timeoutMs"] = "soon"
	hdr, err := Header(s)
	if err != nil || hdr.Limits.Clock != ClockWall || hdr.Limits.TimeoutMS != nil || !hdr.TypeScript || hdr.LineOffset != 1 {
		t.Fatalf("expected lenient limits parsing, got %+v err=%v", hdr, err)
	}
}

func TestRestoreRejectsMalformedHeaderFields(t *testing.T) {
	// Restore validates the header's bytecode hash, base, and state presence.
	vm := NewVM(BareRunHost(), Limits{}, FreshStrings())
	base, _ := CaptureSnapshot(vm, &Capture{Code: ""})
	hash := BytecodeHash(nil)
	header := func(s *Snapshot) map[string]any { return s.Data["header"].(map[string]any) }
	cases := []struct {
		name   string
		mutate func(s *Snapshot)
		want   string
	}{
		{"missing header", func(s *Snapshot) { delete(s.Data, "header") }, "missing header"},
		{"missing source", func(s *Snapshot) { delete(header(s), "source") }, "missing source"},
		{"short base", func(s *Snapshot) { header(s)["base"] = []any{1.0} }, "malformed base"},
		{"non-numeric base", func(s *Snapshot) { header(s)["base"] = []any{"a", 0.0, 0.0, 0.0, 0.0} }, "unsigned integer"},
		{"mismatched base", func(s *Snapshot) { header(s)["base"].([]any)[0] = 9999.0 }, "built-ins do not match"},
		{"missing state", func(s *Snapshot) { delete(s.Data, "state") }, "missing state"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := roundTrip(t, base)
			c.mutate(s)
			fresh := NewVM(BareRunHost(), Limits{}, FreshStrings())
			if err := Restore(fresh, s, hash); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("expected error containing %q, got %v", c.want, err)
			}
		})
	}
}

func TestRestoreRejectsMalformedState(t *testing.T) {
	// Every malformed state section must be rejected with an error rather than a panic.
	vm, prog := richSnapshotVM()
	snap, ref := CaptureSnapshot(vm, &Capture{Code: "", Program: prog})
	if ref != nil {
		t.Fatalf("unexpected refusal: %v", ref)
	}
	cases := []struct{ key, value string }{
		{"strings", `"x"`},
		{"strings", `[[1]]`},
		{"strings", `[[1,true]]`},
		{"strings", `[["a",true,"x"]]`},
		{"atoms", `"x"`},
		{"atoms", `[1]`},
		{"bootCells", `"x"`},
		{"cells", `"x"`},
		{"cells", `["zz"]`},
		{"changed", `"x"`},
		{"changed", `[[1]]`},
		{"changed", `[[99999,{}]]`},
		{"changed", `[[0,"x"]]`},
		{"heap", `"x"`},
		{"heap", `["x"]`},
		{"heap", `[{"kind":"x"}]`},
		{"heap", `[{"kind":0,"proto":-1}]`},
		{"heap", `[{"kind":0,"props":[[1]]}]`},
		{"heap", `[{"kind":0,"props":[["x","u",true,true,true]]}]`},
		{"heap", `[{"kind":0,"props":[[70,"zz",true,true,true]]}]`},
		{"heap", `[{"kind":1,"array":"x"}]`},
		{"heap", `[{"kind":2,"closure":"x"}]`},
		{"heap", `[{"kind":2,"closure":{"proto":0,"upvals":"x","this":"u"}}]`},
		{"heap", `[{"kind":2,"closure":{"proto":0,"upvals":[4294967296],"this":"u"}}]`},
		{"heap", `[{"kind":2,"closure":{"proto":0,"upvals":[],"this":"zz"}}]`},
		{"heap", `[{"kind":4,"map":"x"}]`},
		{"heap", `[{"kind":4,"map":[[1]]}]`},
		{"heap", `[{"kind":4,"map":[["zz","u"]]}]`},
		{"heap", `[{"kind":4,"map":[["u","zz"]]}]`},
		{"heap", `[{"kind":9,"date":"x"}]`},
		{"heap", `[{"kind":11,"headers":"x"}]`},
		{"heap", `[{"kind":13,"buf":"zz"}]`},
		{"heap", `[{"kind":2,"closure":{"proto":0,"upvals":[],"this":"u","home":"zz"}}]`},
		{"heap", `[{"kind":2,"closure":{"proto":0,"upvals":[],"this":"u","fields":"zz"}}]`},
		{"heap", `[{"kind":12,"typedArray":"x"}]`},
		{"heap", `[{"kind":12,"typedArray":{"kind":99,"offset":0,"length":0,"buf":""}}]`},
		{"heap", `[{"kind":12,"typedArray":{"kind":1,"offset":-1,"length":0,"buf":""}}]`},
		{"heap", `[{"kind":12,"typedArray":{"kind":1,"offset":0,"length":"x","buf":""}}]`},
		{"heap", `[{"kind":12,"typedArray":{"kind":1,"offset":0,"length":0,"buf":"zz"}}]`},
		{"heap", `[{"kind":15,"bound":"x"}]`},
		{"heap", `[{"kind":15,"bound":{"target":"zz","this":"u","args":[]}}]`},
		{"heap", `[{"kind":15,"bound":{"target":"u","this":"zz","args":[]}}]`},
		{"heap", `[{"kind":15,"bound":{"target":"u","this":"u","args":"x"}}]`},
		{"heap", `[{"kind":16,"promise":"x"}]`},
		{"heap", `[{"kind":16,"promise":{"state":9,"result":"u","reactions":[]}}]`},
		{"heap", `[{"kind":16,"promise":{"state":0,"result":"zz","reactions":[]}}]`},
		{"heap", `[{"kind":16,"promise":{"state":0,"result":"u","reactions":"x"}}]`},
		{"heap", `[{"kind":16,"promise":{"state":0,"result":"u","reactions":[[1]]}}]`},
		{"heap", `[{"kind":16,"promise":{"state":0,"result":"u","reactions":[["x","u",0]]}}]`},
		{"heap", `[{"kind":16,"promise":{"state":0,"result":"u","reactions":[[1,"zz",0]]}}]`},
		{"heap", `[{"kind":16,"promise":{"state":0,"result":"u","reactions":[[1,"u",256]]}}]`},
		{"heap", `[{"kind":16,"promise":{"state":2,"result":"u","reactions":[],"thrown":"x"}}]`},
		{"heap", `[{"kind":16,"promise":{"state":2,"result":"u","reactions":[],"thrown":{"offset":-1,"trace":"","source":0}}}]`},
		{"heap", `[{"kind":16,"promise":{"state":2,"result":"u","reactions":[],"thrown":{"offset":0,"trace":5,"source":0}}}]`},
		{"heap", `[{"kind":16,"promise":{"state":2,"result":"u","reactions":[],"thrown":{"offset":0,"trace":"","source":"x"}}}]`},
		{"heap", `[{"kind":17,"generator":"x"}]`},
		{"heap", `[{"kind":17,"generator":{"frame":"x","done":false}}]`},
		{"heap", `[{"kind":17,"generator":{"frame":null,"done":"x"}}]`},
		{"stack", `"x"`},
		{"frames", `"x"`},
		{"frames", `["x"]`},
		{"frames", `[{"pc":"x"}]`},
		{"frames", `[{"pc":0,"base":"x"}]`},
		{"frames", `[{"pc":0,"base":0,"this":"zz"}]`},
		{"frames", `[{"pc":0,"base":0,"this":"u","upvals":["x"]}]`},
		{"handlers", `"x"`},
		{"handlers", `[[1]]`},
		{"handlers", `[["x",0,0]]`},
		{"handlers", `[[0,"x",0]]`},
		{"handlers", `[[0,0,"x"]]`},
		{"globals", `"x"`},
		{"globalMap", `"x"`},
		{"globalMap", `[[1]]`},
		{"globalMap", `[["x","u"]]`},
		{"globalMap", `[[70,"zz"]]`},
		{"jobs", `"x"`},
		{"jobs", `[[1]]`},
		{"jobs", `[["zz","u",[]]]`},
		{"jobs", `[["u","zz",[]]]`},
		{"jobs", `[["u","u","x"]]`},
		{"inbox", `"x"`},
		{"inbox", `[[1]]`},
		{"inbox", `[["x","u"]]`},
		{"inbox", `[[1,"lost"]]`},
		{"inbox", `[[1,"nope"]]`},
		{"inbox", `[[1,"host"]]`},
		{"inbox", `[[1,"host","l","o",true,"bad"]]`},
		{"inbox", `[[1,"fail"]]`},
		{"inbox", `[[1,"fail","k",5,[]]]`},
		{"inbox", `[[1,"fail","k","m","x"]]`},
		{"coroutines", `"x"`},
		{"coroutines", `[[1]]`},
		{"coroutines", `[["x",null]]`},
		{"coroutines", `[[1,"x"]]`},
		{"coroutines", `[[1,{"frame":"x"}]]`},
		{"coroutines", `[[1,{"frame":null,"stack":"x"}]]`},
		{"console", `"x"`},
		{"console", `{"counts":"x"}`},
		{"console", `{"counts":{"a":-1}}`},
		{"console", `{"timers":"x"}`},
		{"console", `{"timers":{"a":"bad"}}`},
		{"console", `{"indent":-1}`},
		{"lazyBuiltins", `"x"`},
		{"lazyBuiltins", `[4294967296]`},
		{"session", `"x"`},
		{"session", `{"exports":"zz"}`},
		{"modules", `"x"`},
		{"modules", `{"sources":"x"}`},
		{"modules", `{"sources":[[1]]}`},
		{"modules", `{"sources":[[1,2]]}`},
		{"modules", `{"sources":[["a","b","x"]]}`},
		{"modules", `{"sources":[["a","b",false,-1]]}`},
		{"modules", `{"sources":[],"loads":"x"}`},
		{"host", `"x"`},
		{"host", `{"restarts":"x"}`},
		{"host", `{"restarts":["x"]}`},
		{"host", `{"restarts":[{"call":"x"}]}`},
		{"host", `{"restarts":[{"call":1,"kind":"x"}]}`},
		{"host", `{"restarts":[{"call":1,"kind":0,"promise":"x"}]}`},
		{"host", `{"restarts":[{"call":1,"kind":0,"promise":0,"args":["x"]}]}`},
		{"host", `{"restarts":[{"call":1,"kind":0,"promise":0,"durable":"x"}]}`},
	}
	for _, c := range cases {
		t.Run(c.key+"="+c.value, func(t *testing.T) {
			s := roundTrip(t, snap)
			s.Data["state"].(map[string]any)[c.key] = mustJSON(t, c.value)
			fresh := NewVM(BareRunHost(), Limits{}, FreshStrings())
			fresh.Protos = prog.Protos
			if err := Restore(fresh, s, BytecodeHash(prog)); err == nil {
				t.Fatal("expected Restore to reject malformed state")
			}
		})
	}
}

func TestDecodeValueHelpersRejectMalformedInput(t *testing.T) {
	// Compact VM values reject unknown tags and ids.
	for _, raw := range []any{"x", "s-1", "z5", "o99999999999", 1, []any{}} {
		if _, err := decodeVal(raw); err == nil {
			t.Fatalf("expected decodeVal(%v) to fail", raw)
		}
	}
	if _, err := decodeNum("Infinity"); err == nil {
		t.Fatal("expected decodeNum to reject unknown tags")
	}
	if v, err := decodeVal("-Inf"); err != nil || !math.IsInf(v.Num, -1) {
		t.Fatalf("expected -Inf, got %v (%v)", v, err)
	}

	// Host strings reject non-utf16 tags, malformed unit arrays, and out-of-range units.
	for _, raw := range []string{`5`, `["nope",[]]`, `["utf16","x"]`, `["utf16",[70000]]`, `["utf16"]`} {
		if _, err := decodeHostString(mustJSON(t, raw)); err == nil {
			t.Fatalf("expected decodeHostString(%s) to fail", raw)
		}
	}
	if _, err := decodeHostStrings("x"); err == nil {
		t.Fatal("expected decodeHostStrings to reject non-arrays")
	}

	// Flat host values reject malformed envelopes, containers, and scalars.
	badHost := []string{
		`"x"`, `["hv"]`, `["x",1]`, `["hv",["a",1]]`, `["hv",["a"]]`, `["hv",["a","x"]]`,
		`["hv",["hole"]]`, `["hv",null,null]`, `["hv",["o",1],5]`, `["hv",["o",1],"k",["hole"]]`,
		`["hv",["e","n"]]`, `["hv",["e",5,"m",false,0]]`, `["hv",["e","n",5,false,0]]`,
		`["hv",["e","n","m","x",0]]`, `["hv",["e","n","m",false,"x"]]`, `["hv",["e","n","m",true,0],["hole"]]`,
		`["hv",["e","n","m",false,1],5]`, `["hv",["m",1],["hole"]]`, `["hv",["set",1],["hole"]]`,
		`["hv",5]`, `["hv",[5]]`, `["hv",[]]`, `["hv",["zz"]]`, `["hv",["n"]]`, `["hv",["n","x"]]`,
		`["hv",["f"]]`, `["hv",["date"]]`, `["hv",["date","x"]]`, `["hv",["url"]]`,
		`["hv",["fail","k"]]`, `["hv",["fail","k",5,[]]]`, `["hv",["fail","k","m","x"]]`,
		`["hv",["loc","n"]]`, `["hv",["loc",5,"m"]]`, `["hv",["loc","n",5]]`,
		`["hv",["re","s"]]`, `["hv",["re",5,"g"]]`, `["hv",["sp","x"]]`, `["hv",["hd",[["a"]]]]`,
		`["hv",["hd",[["a",1]]]]`, `["hv",["u8",5]]`, `["hv",["buf","zz"]]`, `["hv",["ta",1]]`,
		`["hv",["ta","x","00"]]`, `["hv",["ta",1,"zz"]]`, `["hv",["utf16",[70000]]]`,
	}
	for _, raw := range badHost {
		if _, err := decodeHostValue(mustJSON(t, raw)); err == nil {
			t.Fatalf("expected decodeHostValue(%s) to fail", raw)
		}
	}

	// Depth limits apply to containers and error nodes alike.
	nested := mustJSON(t, `["hv",["a",1],["a",1],["a",1],["n",1]]`)
	if _, err := decodeHostValueWithin(nested, 2); err == nil {
		t.Fatal("expected container depth limit to be enforced")
	}
	if _, err := decodeHostValueWithin(nested, 3); err != nil {
		t.Fatalf("expected depth 3 to be accepted: %v", err)
	}
	errNested := mustJSON(t, `["hv",["a",1],["e","n","m",true,0],["n",1]]`)
	if _, err := decodeHostValueWithin(errNested, 1); err == nil {
		t.Fatal("expected error node depth limit to be enforced")
	}
	if v, err := decodeHostValue(mustJSON(t, `["hv",["utf16",[97]]]`)); err != nil || v.Kind != HostValString {
		t.Fatalf("expected tagged utf16 scalar to decode, got %+v (%v)", v, err)
	}

	// Flat Data rejects host-only containers and malformed nodes but accepts empty containers.
	badData := []string{
		`"x"`, `["x",1]`, `["hv"]`, `["hv",["a",1]]`, `["hv",["a"]]`, `["hv",["a","x"]]`,
		`["hv",["m",1]]`, `["hv",["o",1],5]`, `["hv",null,null]`, `["hv",["zz"]]`, `["hv",{}]`,
	}
	for _, raw := range badData {
		if _, err := decodeData(mustJSON(t, raw)); err == nil {
			t.Fatalf("expected decodeData(%s) to fail", raw)
		}
	}
	for raw, kind := range map[string]DataKind{
		`["hv",["a",0]]`: DataArray, `["hv",["o",0]]`: DataObject, `["hv",["fm"]]`: DataFunctionMarker, `["hv",["n",1]]`: DataNumber,
	} {
		if d, err := decodeData(mustJSON(t, raw)); err != nil || d.Kind != kind {
			t.Fatalf("expected decodeData(%s) kind %d, got %+v (%v)", raw, kind, d, err)
		}
	}
}

func TestExtendedObjectKindsRoundTrip(t *testing.T) {
	// Capture a VM holding every extended object payload and verify Restore rebuilds each one.
	prog := &Program{Protos: []*FuncProto{
		{Code: []Op{{Kind: OpReturn}}, NLocals: 1},
		{Code: []Op{{Kind: OpLoadConst}, {Kind: OpReturn}}, NLocals: 2},
	}}
	vm := NewVM(BareRunHost(), Limits{}, FreshStrings())
	vm.Protos = prog.Protos
	str := vm.Atoms.AddString("trace-me", false, false)
	objProto := vm.Realm.ObjectProto
	alloc := func(kind ObjKind, fill func(o *Obj)) ID {
		o := NewObj(&objProto, kind)
		fill(&o)
		return vm.Heap.Alloc(o)
	}
	homeID := alloc(KindPlain, func(o *Obj) {})
	closureID := alloc(KindClosure, func(o *Obj) {
		o.Closure = &Closure{Proto: prog.Protos[1], Upvals: []uint32{2}, This: UndefValue(), Home: ObjValue(homeID), Fields: StrValue(str)}
	})
	typedID := alloc(KindTypedArray, func(o *Obj) {
		o.TypedArr = &TypedArray{Kind: TypedUint16, Buf: NewSharedBytes([]byte{1, 2, 3, 4, 5, 6}), Offset: 2, Length: 2}
	})
	boundID := alloc(KindBound, func(o *Obj) {
		o.Bound = &BoundFunc{Target: ObjValue(closureID), This: ObjValue(homeID), Args: []Value{NumValue(1), StrValue(str)}}
	})
	emptyBoundID := alloc(KindBound, func(o *Obj) { o.Bound = &BoundFunc{} })
	promiseID := alloc(KindPromise, func(o *Obj) {
		o.Promise = &PromiseData{
			State:  PromiseRejected,
			Result: StrValue(str),
			Reactions: []Reaction{
				{Promise: 3, Handler: ObjValue(closureID), Kind: 1},
				{Promise: 4, Handler: UndefValue(), Kind: 2},
			},
			Thrown: &Thrown{Offset: 17, Trace: "at main (a.js:1:2)", Source: 1},
		}
	})
	pendingID := alloc(KindPromise, func(o *Obj) { o.Promise = &PromiseData{State: PromisePending, Result: UndefValue()} })
	genID := alloc(KindGenerator, func(o *Obj) {
		o.Generator = &GenState{
			Frame: &SavedFrame{Frame: &Frame{Func: prog.Protos[1], PC: 1, Base: 0, Upvals: []uint32{0}, This: ObjValue(homeID)}, Stack: []Value{NumValue(42)}},
			Done:  false,
		}
	})
	doneGenID := alloc(KindGenerator, func(o *Obj) { o.Generator = &GenState{Done: true} })
	nilIDs := []ID{
		alloc(KindTypedArray, func(o *Obj) {}),
		alloc(KindBound, func(o *Obj) {}),
		alloc(KindPromise, func(o *Obj) {}),
		alloc(KindGenerator, func(o *Obj) {}),
	}

	snap, ref := CaptureSnapshot(vm, &Capture{Code: "", Program: prog})
	if ref != nil {
		t.Fatalf("unexpected refusal: %v", ref)
	}
	fresh := NewVM(BareRunHost(), Limits{}, FreshStrings())
	fresh.Protos = prog.Protos
	if err := Restore(fresh, roundTrip(t, snap), BytecodeHash(prog)); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	want, got := stateOf(t, vm), stateOf(t, fresh)
	for key := range want {
		if !jsonEqual(want[key], got[key]) {
			t.Errorf("state %q did not round-trip:\n want %v\n  got %v", key, want[key], got[key])
		}
	}

	if c := fresh.Heap.Objs[closureID].Closure; c == nil || c.Proto != prog.Protos[1] || c.Home != ObjValue(homeID) || c.Fields != StrValue(str) {
		t.Fatalf("closure home/fields did not round-trip: %+v", c)
	}
	ta := fresh.Heap.Objs[typedID].TypedArr
	if ta == nil || ta.Kind != TypedUint16 || ta.Offset != 2 || ta.Length != 2 || string(ta.Buf.CopyBytes()) != string([]byte{1, 2, 3, 4, 5, 6}) {
		t.Fatalf("typed array did not round-trip: %+v", ta)
	}
	if ta.Buf == vm.Heap.Objs[typedID].TypedArr.Buf {
		t.Fatal("restored typed array must not alias the captured buffer")
	}
	b := fresh.Heap.Objs[boundID].Bound
	if b == nil || b.Target != ObjValue(closureID) || b.This != ObjValue(homeID) || len(b.Args) != 2 || b.Args[0] != NumValue(1) || b.Args[1] != StrValue(str) {
		t.Fatalf("bound function did not round-trip: %+v", b)
	}
	if eb := fresh.Heap.Objs[emptyBoundID].Bound; eb == nil || len(eb.Args) != 0 {
		t.Fatalf("empty bound function did not round-trip: %+v", eb)
	}

	// Verify rejected and pending promise payloads round-trip.
	p := fresh.Heap.Objs[promiseID].Promise
	if p == nil || p.State != PromiseRejected || p.Result != StrValue(str) || len(p.Reactions) != 2 {
		t.Fatalf("promise did not round-trip: %+v", p)
	}
	if r := p.Reactions[0]; r.Promise != 3 || r.Handler != ObjValue(closureID) || r.Kind != 1 {
		t.Fatalf("promise reaction did not round-trip: %+v", r)
	}
	if r := p.Reactions[1]; r.Promise != 4 || r.Handler.Kind != ValUndef || r.Kind != 2 {
		t.Fatalf("promise reaction did not round-trip: %+v", r)
	}
	if th := p.Thrown; th == nil || th.Offset != 17 || th.Trace != "at main (a.js:1:2)" || th.Source != 1 {
		t.Fatalf("promise thrown did not round-trip: %+v", th)
	}
	if pp := fresh.Heap.Objs[pendingID].Promise; pp == nil || pp.State != PromisePending || pp.Thrown != nil || len(pp.Reactions) != 0 {
		t.Fatalf("pending promise did not round-trip: %+v", pp)
	}

	// Verify active/completed generators and nil-payload sentinel objects.
	g := fresh.Heap.Objs[genID].Generator
	if g == nil || g.Done || g.Frame == nil || g.Frame.Frame == nil || g.Frame.Frame.Func != prog.Protos[1] || g.Frame.Frame.PC != 1 ||
		g.Frame.Frame.This != ObjValue(homeID) || len(g.Frame.Stack) != 1 || g.Frame.Stack[0] != NumValue(42) {
		t.Fatalf("generator did not round-trip: %+v", g)
	}
	if dg := fresh.Heap.Objs[doneGenID].Generator; dg == nil || !dg.Done || dg.Frame != nil {
		t.Fatalf("done generator did not round-trip: %+v", dg)
	}
	for _, id := range nilIDs {
		o := fresh.Heap.Objs[id]
		if o.TypedArr != nil || o.Bound != nil || o.Promise != nil || o.Generator != nil {
			t.Fatalf("nil payload for kind %d was materialized: %+v", o.Kind, o)
		}
	}
}

func TestDecodeClosureMissingHomeAndFieldsDefaultToUndefined(t *testing.T) {
	// Older snapshots without home/fields decode those slots as undefined.
	obj, err := decodeObj(&VM{}, mustJSON(t, `{"kind":2,"closure":{"proto":-1,"upvals":[],"this":null}}`))
	if err != nil {
		t.Fatalf("decodeObj failed: %v", err)
	}
	if obj.Closure == nil || obj.Closure.Home.Kind != ValUndef || obj.Closure.Fields.Kind != ValUndef || obj.Closure.This.Kind != ValNull {
		t.Fatalf("unexpected closure: %+v", obj.Closure)
	}
}

func TestDecodeExtendedKindsRejectMalformedInput(t *testing.T) {
	// Malformed extended payloads report invalid-snapshot errors instead of panicking.
	cases := []string{
		`{"kind":12,"typedArray":[]}`,
		`{"kind":12,"typedArray":{"kind":1,"offset":0,"length":0}}`,
		`{"kind":12,"typedArray":{"kind":1,"offset":1e12,"length":0,"buf":""}}`,
		`{"kind":12,"typedArray":{"kind":1,"offset":0,"length":1e12,"buf":""}}`,
		`{"kind":15,"bound":5}`,
		`{"kind":16,"promise":[]}`,
		`{"kind":16,"promise":{"state":0,"result":"u","reactions":[[4294967296,"u",0]]}}`,
		`{"kind":16,"promise":{"state":2,"result":"u","reactions":[],"thrown":{"offset":0,"trace":"t","source":4294967296}}}`,
		`{"kind":17,"generator":[]}`,
		`{"kind":17,"generator":{"frame":{"frame":null,"stack":"x"},"done":true}}`,
		`{"kind":17,"generator":{"frame":null}}`,
	}
	for _, c := range cases {
		_, err := decodeObj(&VM{}, mustJSON(t, c))
		if err == nil || !strings.Contains(err.Error(), "Invalid snapshot") {
			t.Errorf("expected invalid snapshot for %s, got %v", c, err)
		}
	}
}

func TestDecodeRejectsOversizedContainerCounts(t *testing.T) {
	// Crafted container headers claiming more elements than remain must fail fast without allocating.
	dataCases := []string{
		`["hv",["a",1e15]]`,
		`["hv",["o",1e15]]`,
		`["hv",["o",1],"onlyKey"]`,
	}
	for _, c := range dataCases {
		if _, err := decodeData(mustJSON(t, c)); err == nil {
			t.Errorf("decodeData accepted oversized/truncated input: %s", c)
		}
	}

	hvCases := []string{
		`["hv",["a",1e15]]`,
		`["hv",["o",1e15]]`,
		`["hv",["m",1e15]]`,
		`["hv",["set",1e15]]`,
		`["hv",["e","Error","boom",false,1e15]]`,
		`["hv",["e","Error","boom",true,0]]`,
		`["hv",["e","Error","boom",true,1],"causeOnly"]`,
	}
	for _, c := range hvCases {
		if _, err := decodeHostValue(mustJSON(t, c)); err == nil {
			t.Errorf("decodeHostValue accepted oversized/truncated input: %s", c)
		}
	}
}

func TestCaptureBaselineDiffDeterministicWithAndWithoutBootImage(t *testing.T) {
	// Bare VM captures reuse the cached baseline and record only mutated base objects.
	vm := NewVM(BareRunHost(), Limits{}, FreshStrings())
	prog := &Program{}
	capCtx := &Capture{Code: "1", Program: prog}

	s1, ref := CaptureSnapshot(vm, capCtx)
	if ref != nil {
		t.Fatalf("first capture refused: %v", ref)
	}
	changed1 := s1.Data["state"].(map[string]any)["changed"].([]any)
	if len(changed1) != 0 {
		t.Fatalf("expected 0 changed objects on unmodified bare VM, got %d", len(changed1))
	}

	key := vm.Atoms.Intern("extra")
	vm.Heap.Objs[0].SetProp(key, PropSlot{Value: NumValue(42), Writable: true, Enumerable: true})
	s2, ref := CaptureSnapshot(vm, capCtx)
	if ref != nil {
		t.Fatalf("second capture refused: %v", ref)
	}
	changed2 := s2.Data["state"].(map[string]any)["changed"].([]any)
	if len(changed2) != 1 {
		t.Fatalf("expected 1 changed base object, got %d", len(changed2))
	}

	// BootImage captures diff directly against BootImage.HeapObjs without cloning the image.
	img, diag := BuildBootImage([]CompiledModule{{
		Name: "boot.js",
		Code: "({ bootVal: 7 })",
		Execute: func(bvm *VM) (Value, error) {
			// Allocate and export a boot object with one enumerable property.
			id := bvm.Heap.Alloc(NewObj(&bvm.Realm.ObjectProto, KindPlain))
			k := bvm.Atoms.Intern("bootVal")
			bvm.Heap.Objs[id].SetProp(k, PropSlot{Value: NumValue(7), Enumerable: true})
			return ObjValue(id), nil
		},
	}})
	if diag != nil {
		t.Fatalf("BuildBootImage failed: %v", diag)
	}
	bvm := img.NewVM(BareRunHost(), Limits{})
	sb, ref := CaptureSnapshot(bvm, capCtx)
	if ref != nil {
		t.Fatalf("boot VM capture refused: %v", ref)
	}
	changedBoot := sb.Data["state"].(map[string]any)["changed"].([]any)
	if len(changedBoot) != 0 {
		t.Fatalf("expected 0 changed objects on unmodified boot VM, got %d", len(changedBoot))
	}

	// Restore clears any stale GC mark bits when resetting the heap.
	bvm.Heap.Marks = []uint64{1, 2}
	if err := Restore(bvm, sb, BytecodeHash(prog)); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if len(bvm.Heap.Marks) != 0 {
		t.Fatalf("expected stale Marks cleared after Restore, got %v", bvm.Heap.Marks)
	}
}
