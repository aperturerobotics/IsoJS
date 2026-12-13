package vm

import (
	"math"
	"math/big"
	"testing"
)

func TestVmCoreHelpersAndErrors(t *testing.T) {
	// Zero-value Strings initializes its intern table in New.
	v := New(RunHost{}, Limits{}, Strings{})
	if v.Atoms.Interned == nil {
		t.Fatal("New(Strings{}) must initialize Interned map")
	}

	// Verify string, atom, error, and namespace helper methods.
	s := v.StringOfStr("hello")
	if v.Text(s.Str) != "hello" {
		t.Fatalf("StringOfStr = %q", v.Text(s.Str))
	}
	a := v.Atoms.Intern("world")
	if v.Text(v.AtomVal(a).Str) != "world" {
		t.Fatalf("AtomVal = %q", v.Text(v.AtomVal(a).Str))
	}
	inv := v.InvalidData("bad payload")
	if inv.Kind != KindObj || v.Heap.Get(inv.Obj).Failure == nil || v.Heap.Get(inv.Obj).Failure.Kind != DiagnosticInvalidDataValue {
		t.Fatal("InvalidData must produce DiagnosticInvalidDataValue failure")
	}

	// Verify namespace references, exception handler accessors, and template cache accessors.
	ns := v.NsRef(NsPath{Name: a, Root: true})
	if ns.Kind != KindObj || v.Heap.Get(ns.Obj).Kind != ObjNamespace {
		t.Fatal("NsRef failed")
	}
	*v.HandlersMut() = append(*v.HandlersMut(), Handler{PC: 3, SP: 1})
	if len(v.HandlersRef()) != 1 || v.HandlersRef()[0].PC != 3 {
		t.Fatal("HandlersMut/HandlersRef failed")
	}
	*v.TemplateObjsMut() = append(*v.TemplateObjsMut(), v.NewObject())
	if len(v.TemplateObjsRef()) != 1 {
		t.Fatal("TemplateObjsMut/TemplateObjsRef failed")
	}
}

func TestVmLoadBigintsAndGeneratorNext(t *testing.T) {
	// Install Generator.prototype.next before Load so Load caches Realm.GeneratorNext.
	v := newTestVm()
	nextFn := v.Method(v.Realm.GeneratorProto, "next", 1, func(m *Vm, _ Value, _ []Value, _ Id) (Value, error) {
		return Undef(), nil
	})
	prog := &Program{
		Consts: []Value{UndefValue(), UndefValue(), UndefValue()},
		BigInts: []BigIntConst{
			{Index: 0, Value: nil},
			{Index: 1, Value: big.NewInt(0)},
			{Index: 2, Value: big.NewInt(123456)},
		},
		Protos: []*FuncProto{{Code: []Op{{Code: OpReturn}}}},
	}
	v.Load(prog)

	// Verify GeneratorNext caching and BigInt interning.
	if v.Realm.GeneratorNext != nextFn.Obj {
		t.Fatal("Load did not cache GeneratorNext")
	}
	if v.Consts[0].Kind != KindBig || v.Consts[0].Obj != v.Consts[1].Obj {
		t.Fatalf("expected interned BigInt zero: %+v vs %+v", v.Consts[0], v.Consts[1])
	}
	if v.BigOf(v.Consts[2]).String() != "123456" {
		t.Fatalf("BigInt const 2 = %s", v.BigOf(v.Consts[2]).String())
	}
}

func TestVmEqualityAllKinds(t *testing.T) {
	// Prepare values across all Value kinds.
	v := newTestVm()
	o1 := ObjValue(v.NewObject())
	o2 := ObjValue(v.NewObject())
	bIntern1 := v.bigVal(big.NewInt(7))
	bIntern2 := v.bigVal(big.NewInt(7))
	bHost := BigVal(BigSmall(7))

	// Check StrictEq across objects, BigInts, booleans, nullish, symbols, and uninitialized.
	if !v.StrictEq(o1, o1) || v.StrictEq(o1, o2) {
		t.Fatal("StrictEq Obj failed")
	}
	if !v.StrictEq(bIntern1, bIntern2) || !v.StrictEq(bIntern1, bHost) {
		t.Fatal("StrictEq BigInt failed")
	}
	if !v.StrictEq(BoolValue(true), BoolValue(true)) || v.StrictEq(BoolValue(true), BoolValue(false)) {
		t.Fatal("StrictEq Bool failed")
	}
	if !v.StrictEq(UndefValue(), UndefValue()) || !v.StrictEq(NullValue(), NullValue()) {
		t.Fatal("StrictEq Undef/Null failed")
	}
	if !v.StrictEq(SymValue(3), SymValue(3)) || v.StrictEq(SymValue(3), SymValue(4)) {
		t.Fatal("StrictEq Sym failed")
	}
	if v.StrictEq(UninitValue(), UninitValue()) {
		t.Fatal("StrictEq Uninit must be false")
	}
	if !v.SameValueZero(v.StrVal("abc"), v.StrVal("abc")) || v.SameValueZero(v.StrVal("a"), v.StrVal("b")) {
		t.Fatal("SameValueZero non-number failed")
	}
}

func TestVmPropertiesArraysAndAccessors(t *testing.T) {
	v := newTestVm()

	// Exercise array out-of-bounds reads, index growth, overwrite, and length updates.
	arrVal := v.NewArray([]Value{NumValue(10)})
	arr := arrVal.Obj
	if got := v.getObjProp(arr, v.Atoms.Intern("5")); !got.IsUndef() {
		t.Fatalf("out-of-bounds array read = %+v", got)
	}
	if r := v.setProp(arr, v.Atoms.Intern("3"), NumValue(30)); r.IsErr {
		t.Fatalf("array index grow failed: %+v", r.Err)
	}
	if len(v.Heap.Get(arr).Items) != 4 || v.Heap.Get(arr).Items[3].Num != 30 {
		t.Fatalf("array items after grow = %+v", v.Heap.Get(arr).Items)
	}
	if r := v.setProp(arr, v.Atoms.Intern("1"), NumValue(11)); r.IsErr || v.Heap.Get(arr).Items[1].Num != 11 {
		t.Fatal("array index overwrite failed")
	}

	// Extend, truncate, and reject invalid array lengths.
	if r := v.setProp(arr, v.Names.Length, NumValue(6)); r.IsErr || len(v.Heap.Get(arr).Items) != 6 {
		t.Fatal("setArrayLength extend failed")
	}
	if r := v.setProp(arr, v.Names.Length, NumValue(2)); r.IsErr || len(v.Heap.Get(arr).Items) != 2 {
		t.Fatal("setArrayLength truncate failed")
	}
	for _, badLen := range []Value{NumValue(-1), NumValue(1.5), NumValue(float64(MaxArrayItems) + 1), SymValue(1)} {
		if r := v.setProp(arr, v.Names.Length, badLen); !r.IsErr {
			t.Fatalf("expected setArrayLength error for %+v", badLen)
		}
	}

	// Setter-only own property returns undefined on read and invokes setter on write.
	id := v.NewObject()
	kSet := v.Atoms.Intern("s")
	var lastVal float64
	okSetter := v.NativeFunction("set s", 1, func(m *Vm, _ Value, args []Value, _ Id) (Value, error) {
		lastVal = Arg(args, 0).Num
		return Undef(), nil
	}, Undef())
	v.Heap.Get(id).Props.PushNew(kSet, UndefValue(), PropConfigurable)
	p, _ := v.Heap.Get(id).Props.Get(kSet)
	p.Setter = &okSetter

	// Verify setter-only read, successful setter write, and throwing setter write.
	if got := v.getObjProp(id, kSet); !got.IsUndef() {
		t.Fatalf("setter-only read = %+v", got)
	}
	if r := v.setProp(id, kSet, NumValue(42)); r.IsErr || lastVal != 42 {
		t.Fatal("own setter write failed")
	}
	badSetter := v.NativeFunction("set s", 1, func(m *Vm, _ Value, _ []Value, _ Id) (Value, error) {
		return Undef(), m.ThrowTypeError("setter err")
	}, Undef())
	p.Setter = &badSetter
	if r := v.setProp(id, kSet, NumValue(1)); !r.IsErr {
		t.Fatal("expected own setter error")
	}

	// Throwing getter returns undefined via getObjProp.
	kBadGet := v.Atoms.Intern("bg")
	v.DefineGetter(id, kBadGet, v.NativeFunction("get bg", 0, func(m *Vm, _ Value, _ []Value, _ Id) (Value, error) {
		return Undef(), m.ThrowTypeError("getter err")
	}, Undef()))
	if got := v.getObjProp(id, kBadGet); !got.IsUndef() {
		t.Fatalf("getObjProp throwing getter = %+v", got)
	}

	// Inherited setter, inherited read-only, and inherited writable properties.
	proto := v.NewObject()
	child := v.Plain(proto)
	kInhSet := v.Atoms.Intern("is")
	v.Heap.Get(proto).Props.PushNew(kInhSet, UndefValue(), PropConfigurable)
	ps, _ := v.Heap.Get(proto).Props.Get(kInhSet)
	ps.Setter = &okSetter
	if r := v.setProp(child, kInhSet, NumValue(99)); r.IsErr || lastVal != 99 {
		t.Fatal("inherited setter failed")
	}

	// Psychoscript shadows an inherited data property even when it is not
	// writable, unlike the specification; the prototype keeps its value.
	kRO := v.Atoms.Intern("ro")
	v.Heap.Get(proto).Props.PushNew(kRO, NumValue(5), 0)
	if r := v.setProp(child, kRO, NumValue(6)); r.IsErr || v.getObjProp(child, kRO).Num != 6 || v.getObjProp(proto, kRO).Num != 5 {
		t.Fatal("inherited read-only must be shadowed")
	}
	kW := v.Atoms.Intern("w")
	v.Define(proto, kW, NumValue(1))
	if r := v.setProp(child, kW, NumValue(2)); r.IsErr || v.getObjProp(child, kW).Num != 2 {
		t.Fatal("shadowing inherited writable failed")
	}

	// deleteObjProp on missing vs non-configurable keys, and shape wrap-around.
	if r := v.deleteObjProp(child, v.Atoms.Intern("doesNotExist")); r.IsErr || !r.Value.Bool {
		t.Fatal("deleting missing property must return true")
	}
	if !v.deleteObjProp(proto, kRO).IsErr {
		t.Fatal("deleting non-configurable property must return false")
	}
	v.Heap.Shape = math.MaxUint32
	v.reshape(v.Heap.Get(child))
	if v.Heap.Get(child).Shape == 0 {
		t.Fatal("reshape must skip shape 0")
	}
}

func TestVmMathEdgeCases(t *testing.T) {
	// Exercise truthy, toNumber, and toStringText across primitive and object kinds.
	v := newTestVm()
	if v.truthy(UndefValue()) || v.truthy(NullValue()) || v.truthy(BoolValue(false)) || !v.truthy(BoolValue(true)) {
		t.Fatal("truthy basic failed")
	}
	if v.truthy(BigVal(BigSmall(0))) || !v.truthy(BigVal(BigSmall(1))) || !v.truthy(SymValue(1)) {
		t.Fatal("truthy bigint/symbol failed")
	}
	if _, err := v.toNumber(BigVal(BigSmall(1))); err == nil {
		t.Fatal("toNumber(BigInt) must throw")
	}
	if _, err := v.toNumber(ObjValue(v.NewObject())); err == nil {
		t.Fatal("toNumber of an object without valueOf or toString must throw")
	}

	// Verify toStringText for null, bool, BigInt, and ordinary objects.
	if s, err := v.toStringText(NullValue()); err != nil || s != "null" {
		t.Fatalf("toStringText(null) = %q, %v", s, err)
	}
	if s, err := v.toStringText(BoolValue(true)); err != nil || s != "true" {
		t.Fatalf("toStringText(true) = %q, %v", s, err)
	}
	if s, err := v.toStringText(BigVal(BigSmall(12))); err != nil || s != "12" {
		t.Fatalf("toStringText(12n) = %q, %v", s, err)
	}
	if s, err := v.primitiveText(ObjValue(v.NewObject())); err != nil || s != "[object Object]" {
		t.Fatalf("primitiveText(obj) = %q, %v", s, err)
	}
	if _, err := v.toStringText(ObjValue(v.NewObject())); err == nil {
		t.Fatal("toStringText of an object without toString or valueOf must throw")
	}

	// abstractEq cross-kind comparisons with Symbol, plus BigNum.Sign and ParseFloatPrefix.
	if v.abstractEq(SymValue(1), NumValue(1)) {
		t.Fatal("abstractEq(Sym, Num) must be false")
	}
	if v.abstractEq(BoolValue(true), SymValue(1)) {
		t.Fatal("abstractEq(true, Sym) must be false")
	}
	if !v.abstractEq(NumValue(42), v.StrVal("42")) || !v.abstractEq(v.StrVal("42"), NumValue(42)) {
		t.Fatal("abstractEq(Num, Str) must compare numerically")
	}
	negHuge, _ := new(big.Int).SetString("-1000000000000000000000000000000", 10)
	if Big(negHuge).Sign() != -1 {
		t.Fatal("BigNum.Sign negative big.Int failed")
	}
	if got := ParseFloatPrefix("0x"); got != 0 {
		t.Fatalf("ParseFloatPrefix('0x') = %v, want 0", got)
	}
}

func TestVmExecEdgeCases(t *testing.T) {
	// 1. ContinueFrames returns an error when a resumed frame throws.
	v := newTestVm()
	throwProto := &FuncProto{Code: []Op{{Code: OpThrowType, A: 0}}}
	v.Load(&Program{Consts: []Value{v.StrVal("boom")}, Protos: []*FuncProto{throwProto}})
	v.Frames = append(v.Frames, &Frame{Func: throwProto, IsBase: true, Depth: 1})
	if r := v.ContinueFrames(); !r.IsErr {
		t.Fatal("ContinueFrames must report thrown error")
	}

	// 2. Non-base async function called from a normal function returns a resolved promise.
	v2 := newTestVm()
	asyncProto := &FuncProto{IsAsync: true, Code: []Op{{Code: OpInt, Imm: 55}, {Code: OpReturn}}}
	callerProto := &FuncProto{
		Code: []Op{
			{Code: OpClosure, A: 0},
			{Code: OpUndef},
			{Code: OpCall, A: 0},
			{Code: OpReturn},
		},
	}
	v2.Load(&Program{Protos: []*FuncProto{asyncProto, callerProto}})
	callerObj := NewObj(v2.Realm.FunctionProto, ObjClosure)
	callerObj.Closure = &ClosureData{Proto: callerProto, Home: NoID}
	res := v2.Call(ObjValue(v2.Alloc(callerObj)), UndefValue(), nil)
	if res.IsErr || res.Value.Kind != KindObj || v2.Heap.Get(res.Value.Obj).Promise.Value.Num != 55 {
		t.Fatalf("non-base async call failed: %+v", res)
	}

	// 3. OpGetElem in-bounds array access.
	v3 := newTestVm()
	exit, _, isErr := run(t, v3, []Op{
		{Code: OpInt, Imm: 99},
		{Code: OpNewArray, A: 1},
		{Code: OpInt, Imm: 0},
		{Code: OpGetElem},
		{Code: OpReturn},
	}, 0)
	if isErr || exit.Value.Num != 99 {
		t.Fatalf("OpGetElem in-bounds = %+v, isErr=%v", exit, isErr)
	}

	// 4. OpForLoopLt with Symbol local throws in toNumber.
	v6 := newTestVm()
	forProto := &FuncProto{
		Locals: 2,
		Code: []Op{
			{Code: OpConst, A: 0},
			{Code: OpSetLocal, A: 0},
			{Code: OpInt, Imm: 5},
			{Code: OpSetLocal, A: 1},
			{Code: OpForLoopLt, A: 0, B: 1, C: 4},
			{Code: OpReturn},
		},
	}
	v6.Load(&Program{Consts: []Value{SymValue(1)}, Protos: []*FuncProto{forProto}})
	forObj := NewObj(v6.Realm.FunctionProto, ObjClosure)
	forObj.Closure = &ClosureData{Proto: forProto, Home: NoID}
	if r := v6.Call(ObjValue(v6.Alloc(forObj)), UndefValue(), nil); !r.IsErr {
		t.Fatal("OpForLoopLt with Symbol local must throw")
	}

	// Step limit exceeded during OpForLoopLt stops with DiagnosticStepExceeded.
	maxSteps := uint64(1)
	v7 := New(RunHost{}, Limits{MaxSteps: &maxSteps}, NewStrings())
	_, _, isErr = run(t, v7, []Op{
		{Code: OpInt, Imm: 0},
		{Code: OpSetLocal, A: 0},
		{Code: OpInt, Imm: 100},
		{Code: OpSetLocal, A: 1},
		{Code: OpForLoopLt, A: 0, B: 1, C: 4},
		{Code: OpReturn},
	}, 2)
	if !isErr || v7.Fatal == nil || v7.Fatal.Kind != DiagnosticStepExceeded {
		t.Fatalf("expected DiagnosticStepExceeded in OpForLoopLt, got isErr=%v fatal=%+v", isErr, v7.Fatal)
	}
}

func TestVmAdditionalBranchCoverage(t *testing.T) {
	// getProp reads array length directly and arrayIndex rejects non-canonical keys.
	v := NewDefault()
	arr := v.NewArray([]Value{NumValue(1), NumValue(2)})
	if r := v.getProp(arr.Obj, v.Names.Length, arr); r.IsErr || r.Value.Num != 2 {
		t.Fatalf("array length getProp = %+v, want 2", r)
	}
	for _, bad := range []string{"", "01", "12345678901"} {
		if _, ok := arrayIndex(bad); ok {
			t.Fatalf("arrayIndex(%q) should be false", bad)
		}
	}

	// Boolean false conversions in toNumber and toStringText.
	if n, err := v.toNumber(BoolValue(false)); err != nil || n != 0 {
		t.Fatalf("toNumber(false) = %v, %v", n, err)
	}
	if s, err := v.toStringText(BoolValue(false)); err != nil || s != "false" {
		t.Fatalf("toStringText(false) = %q, %v", s, err)
	}

	// Non-base function falling off the end of its bytecode returns undefined to caller.
	calleeProto := &FuncProto{Code: nil}
	callerProto := &FuncProto{
		Code: []Op{
			{Code: OpConst, A: 0},
			{Code: OpUndef},
			{Code: OpCall, A: 0},
			{Code: OpReturn},
		},
	}
	calleeObj := NewObj(v.Realm.FunctionProto, ObjClosure)
	calleeObj.Closure = &ClosureData{Proto: calleeProto, Home: NoID}
	calleeVal := ObjValue(v.Alloc(calleeObj))
	v.Load(&Program{Consts: []Value{calleeVal}, Protos: []*FuncProto{callerProto, calleeProto}})
	callerObj := NewObj(v.Realm.FunctionProto, ObjClosure)
	callerObj.Closure = &ClosureData{Proto: callerProto, Home: NoID}
	if r := v.Call(ObjValue(v.Alloc(callerObj)), UndefValue(), nil); r.IsErr || r.Value.Kind != KindUndef {
		t.Fatalf("implicit return from non-base callee = %+v, want undefined", r)
	}

	// callClosure cleans up the stack and returns RangeError when MaxDepth is reached.
	vDepth := NewDefault()
	vDepth.Frames = make([]*Frame, MaxDepth)
	dObj := NewObj(vDepth.Realm.FunctionProto, ObjClosure)
	dObj.Closure = &ClosureData{Proto: &FuncProto{Code: []Op{{Code: OpReturn}}}, Home: NoID}
	stackBefore := len(vDepth.Stack)
	if r := vDepth.Call(ObjValue(vDepth.Alloc(dObj)), UndefValue(), nil); !r.IsErr {
		t.Fatal("expected RangeError at MaxDepth")
	}
	if len(vDepth.Stack) != stackBefore {
		t.Fatalf("stack not restored after MaxDepth failure: got %d, want %d", len(vDepth.Stack), stackBefore)
	}

	// execCallInstruction stops with DiagnosticStepExceeded when MaxSteps is 0.
	zeroSteps := uint64(0)
	vStep := New(RunHost{}, Limits{MaxSteps: &zeroSteps}, NewStrings())
	noopObj := NewObj(vStep.Realm.FunctionProto, ObjClosure)
	noopObj.Closure = &ClosureData{Proto: &FuncProto{Code: []Op{{Code: OpReturn}}}, Home: NoID}
	noopVal := ObjValue(vStep.Alloc(noopObj))
	stepCaller := &FuncProto{
		Code: []Op{
			{Code: OpConst, A: 0},
			{Code: OpUndef},
			{Code: OpCall, A: 0},
			{Code: OpReturn},
		},
	}

	vStep.Load(&Program{Consts: []Value{noopVal}, Protos: []*FuncProto{stepCaller}})
	stepObj := NewObj(vStep.Realm.FunctionProto, ObjClosure)
	stepObj.Closure = &ClosureData{Proto: stepCaller, Home: NoID}
	rStep := vStep.Call(ObjValue(vStep.Alloc(stepObj)), UndefValue(), nil)
	if !rStep.IsErr || vStep.Fatal == nil || vStep.Fatal.Kind != DiagnosticStepExceeded {
		t.Fatalf("expected DiagnosticStepExceeded in OpCall, got res=%+v fatal=%+v", rStep, vStep.Fatal)
	}

	// Fatal error thrown inside a non-base async frame unwinds past the coroutine.
	vCoro := NewDefault()
	c := vCoro.allocCoroutine(NoID)
	vCoro.Fatal = &FatalError{Kind: DiagnosticExecutionFailure, Message: "fatal"}
	vCoro.Frames = []*Frame{
		{Func: &FuncProto{}, IsBase: true, Kind: FrameKind{Tag: FrameKindNormal}},
		{Func: &FuncProto{}, IsBase: false, Kind: FrameKind{Tag: FrameKindAsync, Coroutine: c}},
	}
	handled, _, _, hasErr := vCoro.handleThrow(UndefValue())
	if handled || !hasErr {
		t.Fatalf("fatal throw in non-base async frame = handled:%v hasErr:%v", handled, hasErr)
	}
}
