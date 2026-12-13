package ops

import (
	"errors"
	"math"
	"math/big"
	"strconv"
	"strings"
	"testing"
)

func TestDeepCircularityAndPropMapIndexing(t *testing.T) {
	// Build a wide object graph (>8 children) to exercise reachesContainerSlow.
	vm := NewVM()
	root := vm.NewOrdinary()
	mid := vm.NewOrdinary()
	vm.Define(root, vm.Atoms.Intern("mid"), ObjVal(mid))

	// Populate >8 properties on mid to trigger both PropMap hash indexing and DFS spill.
	for i := 0; i < 12; i++ {
		child := vm.NewOrdinary()
		k := vm.Atoms.Intern("p" + strconv.Itoa(i))
		vm.Define(mid, k, ObjVal(child))
		if i == 11 {
			vm.Define(child, vm.Atoms.Intern("back"), ObjVal(root))
		}
	}

	// Verify cycle detection across the spilled DFS path.
	if err := vm.RejectCircular(root, ObjVal(mid), "Deep object"); err == nil || !strings.Contains(err.Error(), "circular") {
		t.Fatalf("expected circular error across deep graph, got %v", err)
	}

	// Exercise PropMap.Remove after hash index promotion.
	k5 := vm.Atoms.Intern("p5")
	if ok, err := vm.Delete(ObjVal(mid), k5); err != nil || !ok {
		t.Fatalf("Delete p5 failed: (%v, %v)", ok, err)
	}
	if vm.HasOwn(mid, k5) {
		t.Fatalf("expected p5 to be removed")
	}
	if !vm.HasOwn(mid, vm.Atoms.Intern("p11")) {
		t.Fatalf("expected p11 to remain after removing p5")
	}
}

func TestNamespaceArgumentsFunctionAndExoticOps(t *testing.T) {
	// Exercise Namespace, Arguments, Function name/length, and Exotic hooks.
	vm := NewVM()

	ns := vm.Heap.Alloc(&Obj{Kind: KindNamespace, NsRoot: vm.Atoms.Intern("host")})
	childNs, err := vm.Get(ObjVal(ns), vm.Atoms.Intern("sub"))
	if err != nil || childNs.Tag != TagObj || vm.Heap.Get(childNs.ID).Kind != KindNamespace {
		t.Fatalf("namespace read = (%v, %v)", childNs, err)
	}
	if _, err := vm.GetElem(ObjVal(ns), NumVal(0)); err == nil || !strings.Contains(err.Error(), "string property names") {
		t.Fatalf("expected namespace key error, got %v", err)
	}
	if err := vm.SetObj(ns, vm.Atoms.Intern("x"), NumVal(1)); err == nil {
		t.Fatalf("expected error writing namespace")
	}
	if _, err := vm.Delete(ObjVal(ns), vm.Atoms.Intern("x")); err == nil {
		t.Fatalf("expected error deleting namespace")
	}

	// Arguments object element read, write, and delete.
	argsObj := vm.Heap.Alloc(&Obj{
		Kind:  KindArguments,
		Proto: vm.Realm.ObjectProto,
		Items: []Value{NumVal(11), NumVal(22)},
	})
	if v, err := vm.GetElem(ObjVal(argsObj), NumVal(1)); err != nil || v.Num != 22 {
		t.Fatalf("arguments[1] = (%v, %v)", v, err)
	}
	if err := vm.SetObj(argsObj, vm.Atoms.Intern("1"), NumVal(33)); err != nil {
		t.Fatalf("arguments[1] write failed: %v", err)
	}
	if ok, err := vm.Delete(ObjVal(argsObj), vm.Atoms.Intern("0")); err != nil || !ok {
		t.Fatalf("arguments[0] delete failed: (%v, %v)", ok, err)
	}

	// Native function virtual name/length properties: read-only, deletable unless frozen.
	fn := vm.NewNative("myFn", 2, func(_ *VM, _ Value, _ []Value) (Value, error) { return UndefVal(), nil })
	if v, err := vm.Get(ObjVal(fn), vm.Names.Name); err != nil || vm.Atoms.Get(v.Str) != "myFn" {
		t.Fatalf("fn.name = (%v, %v)", v, err)
	}
	if v, err := vm.Get(ObjVal(fn), vm.Names.Length); err != nil || v.Num != 2 {
		t.Fatalf("fn.length = (%v, %v)", v, err)
	}
	if err := vm.SetObj(fn, vm.Names.Name, vm.NewString("other")); err == nil {
		t.Fatalf("expected read-only error writing fn.name")
	}
	if ok, err := vm.Delete(ObjVal(fn), vm.Names.Name); err != nil || !ok {
		t.Fatalf("Delete fn.name failed: (%v, %v)", ok, err)
	}
	if vm.HasOwn(fn, vm.Names.Name) {
		t.Fatalf("expected fn.name to be deleted")
	}
}

func TestCopyPropsVariantsAndForInStrings(t *testing.T) {
	// Exercise CopyProps with >4 exclusions, string source, and accessor source.
	vm := NewVM()
	src := vm.NewOrdinary()
	var excluded []Atom
	for i := 0; i < 6; i++ {
		k := vm.Atoms.Intern("k" + strconv.Itoa(i))
		vm.Define(src, k, NumVal(float64(i)))
		if i < 5 {
			excluded = append(excluded, k)
		}
	}
	dst := vm.NewOrdinary()
	if err := vm.CopyProps(dst, ObjVal(src), excluded); err != nil {
		t.Fatalf("CopyProps with exclusion set failed: %v", err)
	}
	if vm.HasOwn(dst, vm.Atoms.Intern("k0")) || !vm.HasOwn(dst, vm.Atoms.Intern("k5")) {
		t.Fatalf("CopyProps exclusion set mismatch")
	}

	// String CopyProps and ForInKeys.
	strDst := vm.NewOrdinary()
	if err := vm.CopyProps(strDst, vm.NewString("ab"), nil); err != nil {
		t.Fatalf("CopyProps(string) failed: %v", err)
	}
	if vm.Atoms.Get(vm.GetObj(strDst, vm.Atoms.Intern("1")).Str) != "b" {
		t.Fatalf("CopyProps(string) missing index 1")
	}
	strKeys := vm.ForInKeys(vm.NewString("xy"))
	if len(strKeys) != 2 || vm.Atoms.Get(strKeys[0].Str) != "0" || vm.Atoms.Get(strKeys[1].Str) != "1" {
		t.Fatalf("ForInKeys(string) = %+v", strKeys)
	}
}

func TestConversionsAndOperatorEdgeCases(t *testing.T) {
	// Exercise valueOf/toString fallback, Date hint preference, BigInt comparisons, and LooseEq.
	vm := NewVM()

	// Date prefers toString when hint is Default.
	dateObj := vm.Heap.Alloc(&Obj{Kind: KindDate, Proto: vm.Realm.ObjectProto})
	toStrFn := vm.NewNative("toString", 0, func(vm *VM, _ Value, _ []Value) (Value, error) {
		return vm.NewString("2026-01-01"), nil
	})
	valOfFn := vm.NewNative("valueOf", 0, func(_ *VM, _ Value, _ []Value) (Value, error) {
		return NumVal(999), nil
	})
	vm.Define(dateObj, vm.Names.ToString, ObjVal(toStrFn))
	vm.Define(dateObj, vm.Names.ValueOf, ObjVal(valOfFn))

	primDef, err := vm.PrimitiveOf(ObjVal(dateObj), HintDefault)
	if err != nil || primDef.Tag != TagStr || vm.Atoms.Get(primDef.Str) != "2026-01-01" {
		t.Fatalf("Date PrimitiveOf(Default) = (%v, %v)", primDef, err)
	}
	primNum, err := vm.PrimitiveOf(ObjVal(dateObj), HintNumber)
	if err != nil || primNum.Num != 999 {
		t.Fatalf("Date PrimitiveOf(Number) = (%v, %v)", primNum, err)
	}

	// LooseEq with object-to-primitive coercion on both sides.
	if eq, err := vm.LooseEq(ObjVal(dateObj), vm.NewString("2026-01-01")); err != nil || !eq {
		t.Fatalf("LooseEq(date, str) = (%v, %v)", eq, err)
	}
	if eq, err := vm.LooseEq(vm.NewString("2026-01-01"), ObjVal(dateObj)); err != nil || !eq {
		t.Fatalf("LooseEq(str, date) = (%v, %v)", eq, err)
	}

	// BigInt division by zero and BigInt vs Infinity/NaN LessThan.
	b5 := vm.NewBigInt(big.NewInt(5))
	b0 := vm.NewBigInt(big.NewInt(0))
	if _, err := vm.Arith(ArithDiv, b5, b0); err == nil {
		t.Fatalf("expected RangeError for BigInt division by zero")
	}
	if lt, valid, err := vm.LessThan(b5, NumVal(math.Inf(1)), true); err != nil || !valid || !lt {
		t.Fatalf("5n < +Inf = (%v, %v, %v)", lt, valid, err)
	}
	if lt, valid, err := vm.LessThan(b5, NumVal(math.Inf(-1)), true); err != nil || !valid || lt {
		t.Fatalf("5n < -Inf = (%v, %v, %v)", lt, valid, err)
	}
	if _, valid, err := vm.LessThan(b5, NumVal(math.NaN()), true); err != nil || valid {
		t.Fatalf("5n < NaN should have valid=false")
	}

	// Symbol + String throws TypeError.
	if _, err := vm.Add(SymVal(SymIterator), vm.NewString("x")); err == nil {
		t.Fatalf("expected TypeError for Symbol + String")
	}

	// Opaque values in NumberOf and StringOf.
	prom := ObjVal(vm.NewPromise())
	if n, err := vm.NumberOf(prom); err != nil || !math.IsNaN(n) {
		t.Fatalf("NumberOf(Promise) = (%v, %v), want NaN", n, err)
	}
	if sid, err := vm.StringOf(prom); err != nil || vm.Atoms.Get(sid) != "[object Promise]" {
		t.Fatalf("StringOf(Promise) = (%q, %v)", vm.Atoms.Get(sid), err)
	}
}

func TestGeneratorAndAsyncIteratorEdgeCases(t *testing.T) {
	// Exercise generator SyncDelegateStep, IterClose, custom async iterator, and AsyncClose.
	vm := NewVM()
	gen := vm.Heap.Alloc(&Obj{Kind: KindGenerator, Proto: vm.Realm.IterProto, GenState: GenSuspended})
	var closedGen bool
	vm.Hooks.ResumeGenerator = func(_ *VM, id ID, mode uint8, received Value) (Value, bool, error) {
		if mode == 1 {
			closedGen = true
			vm.Heap.Get(id).GenState = GenCompleted
			return received, true, nil
		}
		return NumVal(42), false, nil
	}

	step, err := vm.SyncDelegateStep(ObjVal(gen), ReqNext, UndefVal())
	if err != nil || !step.Handled || step.Done || step.Val.Num != 42 {
		t.Fatalf("SyncDelegateStep(gen, next) = (%+v, %v)", step, err)
	}
	if err := vm.IterClose(ObjVal(gen)); err != nil || !closedGen {
		t.Fatalf("IterClose(gen) = (%v, closed=%v)", err, closedGen)
	}

	// Custom async iterator with [Symbol.asyncIterator] and return().
	asyncIterObj := vm.NewOrdinary()
	asyncNext := vm.NewNative("next", 0, func(vm *VM, _ Value, _ []Value) (Value, error) {
		return vm.iterResult(NumVal(88), false), nil
	})
	asyncRet := vm.NewNative("return", 0, func(vm *VM, _ Value, _ []Value) (Value, error) {
		return vm.iterResult(UndefVal(), true), nil
	})
	vm.Define(asyncIterObj, vm.Names.Next, ObjVal(asyncNext))
	vm.Define(asyncIterObj, vm.Names.Return, ObjVal(asyncRet))

	asyncIterable := vm.NewOrdinary()
	symAsync := vm.NewNative("asyncIterator", 0, func(_ *VM, _ Value, _ []Value) (Value, error) {
		return ObjVal(asyncIterObj), nil
	})
	vm.Define(asyncIterable, SymAsyncIterator, ObjVal(symAsync))

	gotAsync, err := vm.GetAsyncIterator(ObjVal(asyncIterable), IterForAwait, 0)
	if err != nil || gotAsync.ID != asyncIterObj {
		t.Fatalf("GetAsyncIterator(custom) = (%v, %v)", gotAsync, err)
	}
	res, called, err := vm.DelegateCall(gotAsync, ReqNext, nil, UndefVal(), 0)
	if err != nil || !called || vm.GetObj(res.ID, vm.Names.Value).Num != 88 {
		t.Fatalf("DelegateCall(custom async, next) = (%v, %v, %v)", res, called, err)
	}
	if _, calledThrow, err := vm.DelegateCall(gotAsync, ReqThrow, nil, UndefVal(), 0); err != nil || calledThrow {
		t.Fatalf("DelegateCall(missing throw) = (called=%v, err=%v)", calledThrow, err)
	}
	closeRes, closed, err := vm.AsyncClose(gotAsync, 0)
	if err != nil || !closed || !vm.GetObj(closeRes.ID, vm.Names.Done).Bool {
		t.Fatalf("AsyncClose(custom async) = (%v, %v, %v)", closeRes, closed, err)
	}
}

// TestDestructuredReadsOnPromisesAndPlainValues checks destructuring reads on plain values, primitives, and promises.
func TestDestructuredReadsOnPromisesAndPlainValues(t *testing.T) {
	vm := NewVM()
	k := vm.Atoms.Intern("then2")

	// Non-Promise object and primitive fall through to Get/GetElem.
	obj := vm.NewOrdinary()
	vm.Define(obj, k, NumVal(7))
	if v, err := vm.GetDestructured(ObjVal(obj), k); err != nil || v.Num != 7 {
		t.Fatalf("GetDestructured(obj) = (%v, %v)", v, err)
	}
	if v, err := vm.GetDestructured(vm.NewString("abc"), vm.Names.Length); err != nil || v.Num != 3 {
		t.Fatalf("GetDestructured(str).length = (%v, %v)", v, err)
	}
	if _, err := vm.GetDestructured(NullVal(), k); err == nil {
		t.Fatalf("GetDestructured(null) should fail")
	}
	if v, err := vm.GetElemDestructured(ObjVal(obj), vm.NewString("then2")); err != nil || v.Num != 7 {
		t.Fatalf("GetElemDestructured(obj) = (%v, %v)", v, err)
	}
	arr := vm.NewArray([]Value{NumVal(1), NumVal(2)})
	if v, err := vm.GetElemDestructured(ObjVal(arr), NumVal(1)); err != nil || v.Num != 2 {
		t.Fatalf("GetElemDestructured(arr, 1) = (%v, %v)", v, err)
	}
	if _, err := vm.GetElemDestructured(UndefVal(), NumVal(0)); err == nil {
		t.Fatalf("GetElemDestructured(undefined) should fail")
	}

	// Promise without hook: missing key reads as is; own key reads its value.
	prom := vm.NewPromise()
	vm.Define(prom, k, NumVal(3))
	if v, err := vm.GetDestructured(ObjVal(prom), k); err != nil || v.Num != 3 {
		t.Fatalf("GetDestructured(promise own) = (%v, %v)", v, err)
	}
	absent := vm.Atoms.Intern("reallyAbsent")
	if v, err := vm.GetDestructured(ObjVal(prom), absent); err != nil || v.Tag != TagUndef {
		t.Fatalf("GetDestructured(promise absent) = (%v, %v)", v, err)
	}
	// A lazily-materialised built-in slot reads as Uninit until the hook resolves it.
	missing := vm.Atoms.Intern("absentKey")
	vm.Heap.Get(prom).Props.Insert(missing, UninitVal(), PropHidden)
	if v, err := vm.GetDestructured(ObjVal(prom), missing); err != nil || v.Tag != TagUninit {
		t.Fatalf("GetDestructured(promise lazy, no hook) = (%v, %v)", v, err)
	}

	// Promise with AccessorRead hook consulted only for missing keys.
	var hookCalls int
	vm.Hooks.AccessorRead = func(vm *VM, id ID, key Atom) (Value, error) {
		hookCalls++
		if id != prom || key != missing {
			t.Fatalf("AccessorRead(%v, %v) unexpected", id, key)
		}
		return NumVal(99), nil
	}
	if v, err := vm.GetDestructured(ObjVal(prom), missing); err != nil || v.Num != 99 || hookCalls != 1 {
		t.Fatalf("GetDestructured(promise, hook) = (%v, %v, calls=%d)", v, err, hookCalls)
	}
	if v, err := vm.GetDestructured(ObjVal(prom), k); err != nil || v.Num != 3 || hookCalls != 1 {
		t.Fatalf("GetDestructured(promise own, hook) = (%v, %v, calls=%d)", v, err, hookCalls)
	}
	if v, err := vm.GetDestructured(ObjVal(prom), absent); err != nil || v.Tag != TagUndef || hookCalls != 1 {
		t.Fatalf("GetDestructured(promise absent, hook) = (%v, %v, calls=%d)", v, err, hookCalls)
	}
	if v, err := vm.GetElemDestructured(ObjVal(prom), vm.NewString("absentKey")); err != nil || v.Num != 99 || hookCalls != 2 {
		t.Fatalf("GetElemDestructured(promise, hook) = (%v, %v, calls=%d)", v, err, hookCalls)
	}
	vm.Hooks.AccessorRead = func(*VM, ID, Atom) (Value, error) {
		return Value{}, &ThrownError{Val: NumVal(-1)}
	}
	if _, err := vm.GetDestructured(ObjVal(prom), missing); err == nil || thrownVal(t, err).Num != -1 {
		t.Fatalf("GetDestructured hook error not propagated: %v", err)
	}

	// KeyOf failure on a Promise base surfaces before the read.
	badKey := vm.NewOrdinary()
	defineAccessor(vm, badKey, SymToPrimitive, throwFn(vm, NumVal(13)), UndefVal())
	if _, err := vm.GetElemDestructured(ObjVal(prom), ObjVal(badKey)); err == nil || thrownVal(t, err).Num != 13 {
		t.Fatalf("GetElemDestructured(promise, bad key) err = %v", err)
	}
	// KeyOf failure on a non-Promise base too.
	if _, err := vm.GetElemDestructured(ObjVal(obj), ObjVal(badKey)); err == nil || thrownVal(t, err).Num != 13 {
		t.Fatalf("GetElemDestructured(obj, bad key) err = %v", err)
	}
	if _, err := vm.GetElem(ObjVal(obj), ObjVal(badKey)); err == nil {
		t.Fatalf("GetElem(obj, bad key) should fail")
	}
}

// TestInheritedArrayElements verifies hole lookup across array prototype chains and sparse tails.
func TestInheritedArrayElements(t *testing.T) {
	vm := NewVM()

	// Prototype array supplies holes of the child array.
	proto := vm.NewArray([]Value{NumVal(10), NumVal(11), NumVal(12)})
	child := vm.Heap.Alloc(&Obj{Kind: KindArray, Proto: proto, Items: []Value{UninitVal(), NumVal(1)}})

	// Index 0: atom "0" is interned by NewVM or this call; either path must find 10.
	vm.Atoms.Intern("0")
	if v, err := vm.GetElem(ObjVal(child), NumVal(0)); err != nil || v.Num != 10 {
		t.Fatalf("child[0] (interned) = (%v, %v)", v, err)
	}
	// Own element wins over inherited.
	if v, err := vm.GetElem(ObjVal(child), NumVal(1)); err != nil || v.Num != 1 {
		t.Fatalf("child[1] = (%v, %v)", v, err)
	}

	// Large index never interned: walks prototype arrays directly.
	bigIdx := 4321
	if _, ok := vm.Atoms.Lookup(strconv.Itoa(bigIdx)); ok {
		t.Fatalf("test precondition: %d already interned", bigIdx)
	}
	items := make([]Value, bigIdx+1)
	for i := range items {
		items[i] = UninitVal()
	}
	items[bigIdx] = NumVal(77)
	farProto := vm.Heap.Alloc(&Obj{Kind: KindArray, Proto: vm.Realm.ObjectProto, Items: items})
	mid := vm.Heap.Alloc(&Obj{Kind: KindOrdinary, Proto: farProto})
	kid := vm.Heap.Alloc(&Obj{Kind: KindArray, Proto: mid})
	if v, ok := vm.inheritedElem(kid, bigIdx); !ok || v.Num != 77 {
		t.Fatalf("inheritedElem(uninterned) = (%v, %v)", v, ok)
	}
	if v := vm.missingElem(kid, bigIdx); v.Num != 77 {
		t.Fatalf("missingElem(uninterned) = %v", v)
	}
	// Uninterned index that is a hole all the way up.
	if _, ok := vm.inheritedElem(kid, bigIdx-1); ok {
		t.Fatalf("inheritedElem(hole) should miss")
	}
	if v := vm.missingElem(kid, bigIdx+5); v.Tag != TagUndef {
		t.Fatalf("missingElem(out of range) = %v", v)
	}

	// Interned index absent from the prototype chain.
	vm.Atoms.Intern("2")
	shortProto := vm.NewArray([]Value{NumVal(1)})
	kid2 := vm.Heap.Alloc(&Obj{Kind: KindArray, Proto: shortProto})
	if _, ok := vm.inheritedElem(kid2, 2); ok {
		t.Fatalf("inheritedElem(interned, absent) should miss")
	}
	if v, err := vm.GetElem(ObjVal(kid2), NumVal(2)); err != nil || v.Tag != TagUndef {
		t.Fatalf("kid2[2] = (%v, %v)", v, err)
	}

	// No prototype at all.
	orphan := vm.Heap.Alloc(&Obj{Kind: KindArray})
	if _, ok := vm.inheritedElem(orphan, 0); ok {
		t.Fatalf("inheritedElem(orphan) should miss")
	}
	if v := vm.missingElem(orphan, 0); v.Tag != TagUndef {
		t.Fatalf("missingElem(orphan) = %v", v)
	}

	// ownFarElem on dense, sparse-with-entry, and sparse-without-interned-atom arrays.
	dense := vm.NewArray([]Value{NumVal(1)})
	if _, ok := vm.ownFarElem(dense, 0); ok {
		t.Fatalf("ownFarElem(dense) should miss")
	}
	sparse := vm.NewArray(nil)
	vm.Define(sparse, vm.Atoms.Intern(strconv.Itoa(MaxArrayLen+5)), NumVal(42))
	if vm.Heap.Get(sparse).Flags&ObjSparse == 0 {
		t.Fatalf("expected sparse array")
	}
	if v, ok := vm.ownFarElem(sparse, MaxArrayLen+5); !ok || v.Num != 42 {
		t.Fatalf("ownFarElem(sparse) = (%v, %v)", v, ok)
	}
	if v, err := vm.GetElem(ObjVal(sparse), NumVal(MaxArrayLen+5)); err != nil || v.Num != 42 {
		t.Fatalf("sparse[far] = (%v, %v)", v, err)
	}
	if _, ok := vm.ownFarElem(sparse, 987654); ok {
		t.Fatalf("ownFarElem(sparse, uninterned) should miss")
	}
	vm.Atoms.Intern("123456")
	if _, ok := vm.ownFarElem(sparse, 123456); ok {
		t.Fatalf("ownFarElem(sparse, interned but absent) should miss")
	}
	if n := vm.ArrayLen(sparse); n != MaxArrayLen+6 {
		t.Fatalf("ArrayLen(sparse) = %d", n)
	}
}

// TestReachesContainerGraphs exercises circularity detection across inline and spilled DFS graphs.
func TestReachesContainerGraphs(t *testing.T) {
	vm := NewVM()
	name := func(i int) Atom { return vm.Atoms.Intern("n" + strconv.Itoa(i)) }

	// Non-object and non-contained containers short-circuit.
	c := vm.NewOrdinary()
	if err := vm.RejectCircular(c, NumVal(1), "X"); err != nil {
		t.Fatalf("RejectCircular(primitive) = %v", err)
	}
	if err := vm.RejectCircular(c, ObjVal(c), "Self"); err == nil || !strings.Contains(err.Error(), "Self contains a circular value") {
		t.Fatalf("RejectCircular(self) = %v", err)
	}
	// other -> c stored without marking c contained: the check is skipped.
	other := vm.NewArray(nil)
	vm.Heap.Get(other).Items = []Value{ObjVal(c)}
	if err := vm.RejectCircular(c, ObjVal(other), "X"); err != nil {
		t.Fatalf("RejectCircular(not contained) = %v", err)
	}
	holder := vm.NewOrdinary()
	vm.Define(holder, name(1), ObjVal(c)) // marks c contained
	if err := vm.RejectCircular(c, ObjVal(other), "X"); err == nil {
		t.Fatalf("RejectCircular(contained cycle) should fail")
	}
	// No cycle: acyclic object reachable graph.
	leaf := vm.NewOrdinary()
	if err := vm.RejectCircular(c, ObjVal(leaf), "X"); err != nil {
		t.Fatalf("RejectCircular(acyclic) = %v", err)
	}

	// isTraversableDataKind coverage.
	for _, k := range []ObjKindTag{KindArray, KindArguments, KindOrdinary, KindHostItems, KindError} {
		if !isTraversableDataKind(k) {
			t.Fatalf("kind %v should be traversable", k)
		}
	}
	for _, k := range []ObjKindTag{KindPromise, KindNative, KindMap, KindNamespace} {
		if isTraversableDataKind(k) {
			t.Fatalf("kind %v should not be traversable", k)
		}
	}

	// Start itself non-traversable.
	fn := vm.NewNative("f", 0, func(*VM, Value, []Value) (Value, error) { return UndefVal(), nil })
	vm.Define(fn, name(2), ObjVal(c))
	if vm.reachesContainer(c, fn) {
		t.Fatalf("function start should not be traversed")
	}
	// start == container.
	if !vm.reachesContainer(c, c) {
		t.Fatalf("reachesContainer(c, c) should be true")
	}

	// Function and promise nested in a container are not traversed; accessors skipped.
	box := vm.NewOrdinary()
	prom := vm.NewPromise()
	vm.Define(prom, name(3), ObjVal(c))
	vm.Define(box, name(4), ObjVal(fn))
	vm.Define(box, name(5), ObjVal(prom))
	defineAccessor(vm, box, name(6), constFn(vm, ObjVal(c)), UndefVal())
	pairID := vm.Heap.Get(box).Props.Prop(name(6)).Val.ID
	_ = pairID
	if vm.reachesContainer(c, box) {
		t.Fatalf("opaque children and accessors must not be traversed")
	}

	// Diamond graph exercises the inline seen-check.
	top := vm.NewOrdinary()
	l, r := vm.NewOrdinary(), vm.NewOrdinary()
	shared := vm.NewOrdinary()
	vm.Define(top, name(0), ObjVal(l))
	vm.Define(top, name(1), ObjVal(r))
	vm.Define(l, name(0), ObjVal(shared))
	vm.Define(r, name(0), ObjVal(shared))
	if vm.reachesContainer(c, top) {
		t.Fatalf("diamond should not reach container")
	}
	vm.Define(shared, name(9), ObjVal(c))
	if !vm.reachesContainer(c, top) {
		t.Fatalf("diamond should reach container through shared")
	}

	// Cyclic graph without the container terminates.
	a1, a2 := vm.NewOrdinary(), vm.NewOrdinary()
	vm.Define(a1, name(0), ObjVal(a2))
	vm.Define(a2, name(0), ObjVal(a1))
	if vm.reachesContainer(c, a1) {
		t.Fatalf("cycle without container should be false")
	}

	// Arrays and arguments traversed inline.
	argsObj := vm.Heap.Alloc(&Obj{Kind: KindArguments, Items: []Value{NumVal(1), ObjVal(c)}})
	if !vm.reachesContainer(c, argsObj) {
		t.Fatalf("arguments item should reach container")
	}
	inner := vm.NewOrdinary()
	vm.Define(inner, name(0), ObjVal(c))
	arrIn := vm.NewArray([]Value{NumVal(1), ObjVal(inner)})
	if !vm.reachesContainer(c, arrIn) {
		t.Fatalf("array -> object -> container should be true")
	}
	if vm.reachesContainer(c, vm.NewArray([]Value{NumVal(1), ObjVal(leaf)})) {
		t.Fatalf("array without container should be false")
	}

	// Deep chain (>8 nodes) spills when seen fills up.
	mkChain := func(n int, end Value) ID {
		head := vm.NewOrdinary()
		cur := head
		for i := 0; i < n; i++ {
			nx := vm.NewOrdinary()
			vm.Define(cur, name(0), ObjVal(nx))
			cur = nx
		}
		if end.Tag == TagObj {
			vm.Define(cur, name(0), end)
		}
		return head
	}
	if !vm.reachesContainer(c, mkChain(20, ObjVal(c))) {
		t.Fatalf("deep chain should reach container")
	}
	if vm.reachesContainer(c, mkChain(20, UndefVal())) {
		t.Fatalf("deep chain without container should be false")
	}
	// Deep cyclic chain without container (slow-path dup detection).
	cycHead := mkChain(15, UndefVal())
	tail := cycHead
	for {
		nx := vm.GetObj(tail, name(0))
		if nx.Tag != TagObj {
			break
		}
		tail = nx.ID
	}
	vm.Define(tail, name(0), ObjVal(cycHead))
	if vm.reachesContainer(c, cycHead) {
		t.Fatalf("deep cycle without container should be false")
	}

	// Wide array (>8 object items) spills during array traversal.
	wide := make([]Value, 12)
	for i := range wide {
		wide[i] = ObjVal(vm.NewOrdinary())
	}
	wideArr := vm.NewArray(wide)
	if vm.reachesContainer(c, wideArr) {
		t.Fatalf("wide array without container should be false")
	}
	inner2 := vm.NewOrdinary()
	vm.Define(inner2, name(0), ObjVal(c))
	wide2 := append(append([]Value(nil), wide...), ObjVal(inner2))
	wide2 = append([]Value{ObjVal(inner2)}, wide2...)
	if !vm.reachesContainer(c, vm.NewArray(wide2)) {
		t.Fatalf("wide array with nested container should be true")
	}

	// Slow path: arrays, arguments, opaque kinds, accessors, duplicates.
	slowBox := vm.NewOrdinary()
	defineAccessor(vm, slowBox, name(1), constFn(vm, ObjVal(c)), UndefVal())
	vm.Define(slowBox, name(2), ObjVal(fn))
	dupTarget := vm.NewOrdinary()
	slowArr := vm.NewArray([]Value{ObjVal(dupTarget), ObjVal(dupTarget), NumVal(0), ObjVal(slowBox)})
	slowArgs := vm.Heap.Alloc(&Obj{Kind: KindArguments, Items: []Value{ObjVal(slowArr), ObjVal(prom)}})
	if vm.reachesContainer(c, mkChain(12, ObjVal(slowArgs))) {
		t.Fatalf("slow path without container should be false")
	}
	if vm.reachesContainerSlow(c, slowArgs, nil, []ID{leaf}) {
		t.Fatalf("reachesContainerSlow direct (no container) should be false")
	}
	finalArr := vm.NewArray([]Value{NumVal(1), ObjVal(c)})
	if !vm.reachesContainer(c, mkChain(12, ObjVal(finalArr))) {
		t.Fatalf("slow path array containing container should be true")
	}
	if !vm.reachesContainerSlow(c, leaf, []ID{finalArr}, nil) {
		t.Fatalf("reachesContainerSlow direct should be true")
	}

	// RejectCircular end-to-end over a deep graph.
	deep := mkChain(10, ObjVal(c))
	if err := vm.RejectCircular(c, ObjVal(deep), "Deep"); err == nil {
		t.Fatalf("RejectCircular(deep cycle) should fail")
	}
}

func TestForInKeysChains(t *testing.T) {
	vm := NewVM()
	texts := func(vals []Value) []string {
		var out []string
		for _, v := range vals {
			out = append(out, textOf(vm, v))
		}
		return out
	}
	eq := func(got []string, want ...string) bool {
		return strings.Join(got, ",") == strings.Join(want, ",")
	}

	for _, v := range []Value{UndefVal(), NullVal(), NumVal(3), BoolVal(true), SymVal(SymIterator), bigOf(vm, 1)} {
		if keys := vm.ForInKeys(v); keys != nil {
			t.Fatalf("ForInKeys(%v) = %v, want nil", v, keys)
		}
	}
	if keys := vm.ForInKeys(vm.NewString("")); len(keys) != 0 {
		t.Fatalf("ForInKeys(\"\") = %v", keys)
	}

	base := vm.Heap.Alloc(&Obj{Kind: KindOrdinary})
	vm.Define(base, vm.Atoms.Intern("a"), NumVal(1))
	vm.Define(base, vm.Atoms.Intern("shadow"), NumVal(1))
	vm.Define(base, vm.Atoms.Intern("hiddenAbove"), NumVal(1))
	vm.DefineHidden(base, vm.Atoms.Intern("hiddenBase"), NumVal(1))
	mid := vm.Heap.Alloc(&Obj{Kind: KindOrdinary, Proto: base})
	vm.Define(mid, vm.Atoms.Intern("b"), NumVal(2))
	vm.Define(mid, vm.Atoms.Intern("shadow"), NumVal(2))
	vm.DefineHidden(mid, vm.Atoms.Intern("hiddenAbove"), NumVal(2))
	top := vm.Heap.Alloc(&Obj{Kind: KindOrdinary, Proto: mid})
	vm.Define(top, vm.Atoms.Intern("c"), NumVal(3))
	vm.Define(top, SymIterator, NumVal(0))

	if got := texts(vm.ForInKeys(ObjVal(top))); !eq(got, "c", "b", "shadow", "a") {
		t.Fatalf("ForInKeys(chain) = %v", got)
	}

	// Arrays in the chain: own indices and length shadow prototype keys.
	protoArr := vm.Heap.Alloc(&Obj{Kind: KindArray, Proto: base, Items: []Value{NumVal(0), NumVal(1), NumVal(2)}})
	childArr := vm.Heap.Alloc(&Obj{Kind: KindArray, Proto: protoArr, Items: []Value{NumVal(9), UninitVal()}})
	if got := texts(vm.ForInKeys(ObjVal(childArr))); !eq(got, "0", "1", "2", "a", "shadow", "hiddenAbove") {
		t.Fatalf("ForInKeys(array chain) = %v", got)
	}
	// Arguments object over an ordinary with a "length" key that is not shadowed.
	lenProto := vm.Heap.Alloc(&Obj{Kind: KindOrdinary})
	vm.Define(lenProto, vm.Names.Length, NumVal(5))
	vm.Define(lenProto, vm.Atoms.Intern("0"), NumVal(5))
	argsObj := vm.Heap.Alloc(&Obj{Kind: KindArguments, Proto: lenProto, Items: []Value{NumVal(1)}})
	if got := texts(vm.ForInKeys(ObjVal(argsObj))); !eq(got, "0", "length") {
		t.Fatalf("ForInKeys(arguments) = %v", got)
	}
	arrOverLen := vm.Heap.Alloc(&Obj{Kind: KindArray, Proto: lenProto})
	if got := texts(vm.ForInKeys(ObjVal(arrOverLen))); !eq(got, "0") {
		t.Fatalf("ForInKeys(array over length) = %v", got)
	}
}

func TestKeyOfVariants(t *testing.T) {
	vm := NewVM()
	check := func(v Value, want string) {
		t.Helper()
		a, err := vm.KeyOf(v)
		if err != nil || vm.KeyText(a) != want {
			t.Fatalf("KeyOf(%v) = (%q, %v), want %q", v, vm.KeyText(a), err, want)
		}
	}
	check(NumVal(1.5), "1.5")
	check(NumVal(-0.0), "0")
	check(NumVal(1e21), "1e+21")
	check(NumVal(math.NaN()), "NaN")
	check(bigOf(vm, -12345678901), "-12345678901")
	check(BoolVal(true), "true")
	check(BoolVal(false), "false")
	check(NullVal(), "null")
	check(UndefVal(), "undefined")
	check(vm.NewString("x"), "x")
	if a, err := vm.KeyOf(SymVal(SymAsyncIterator)); err != nil || a != SymAsyncIterator {
		t.Fatalf("KeyOf(symbol) = (%v, %v)", a, err)
	}

	// Object with toString.
	o := vm.NewOrdinary()
	vm.Define(o, vm.Names.ToString, constFn(vm, vm.NewString("custom")))
	check(ObjVal(o), "custom")
	// Object whose toPrimitive returns a number / symbol.
	n := vm.NewOrdinary()
	vm.Define(n, SymToPrimitive, constFn(vm, NumVal(4)))
	check(ObjVal(n), "4")
	s := vm.NewOrdinary()
	vm.Define(s, SymToPrimitive, constFn(vm, SymVal(SymIterator)))
	if a, err := vm.KeyOf(ObjVal(s)); err != nil || a != SymIterator {
		t.Fatalf("KeyOf(toPrimitive->symbol) = (%v, %v)", a, err)
	}
	// Opaque object keeps itself as primitive and stringifies.
	check(ObjVal(vm.NewPromise()), "[object Promise]")

	// toString throws.
	bad := vm.NewOrdinary()
	vm.Define(bad, vm.Names.ToString, throwFn(vm, NumVal(8)))
	vm.Define(bad, vm.Names.ValueOf, throwFn(vm, NumVal(9)))
	if _, err := vm.KeyOf(ObjVal(bad)); err == nil || thrownVal(t, err).Num != 8 {
		t.Fatalf("KeyOf(toString throws) err = %v", err)
	}
	// toPrimitive non-callable.
	nc := vm.NewOrdinary()
	vm.Define(nc, SymToPrimitive, NumVal(1))
	if _, err := vm.KeyOf(ObjVal(nc)); err == nil || !strings.Contains(err.Error(), "Symbol.toPrimitive") {
		t.Fatalf("KeyOf(non-callable toPrimitive) err = %v", err)
	}
	// toPrimitive returns an object.
	ro := vm.NewOrdinary()
	vm.Define(ro, SymToPrimitive, constFn(vm, ObjVal(vm.NewOrdinary())))
	if _, err := vm.KeyOf(ObjVal(ro)); err == nil || !strings.Contains(err.Error(), "Cannot convert object") {
		t.Fatalf("KeyOf(toPrimitive object) err = %v", err)
	}
}

func TestInstanceOfVariants(t *testing.T) {
	vm := NewVM()
	ctor := vm.NewNative("C", 0, func(*VM, Value, []Value) (Value, error) { return UndefVal(), nil })
	protoObj := vm.NewOrdinary()
	vm.Define(ctor, vm.Names.Prototype, ObjVal(protoObj))

	// Non-object and non-callable RHS.
	for _, rhs := range []Value{NumVal(1), vm.NewString("x"), UndefVal(), ObjVal(vm.NewOrdinary())} {
		if _, err := vm.InstanceOf(ObjVal(vm.NewOrdinary()), rhs); err == nil || !strings.Contains(err.Error(), "not callable") {
			t.Fatalf("InstanceOf(_, %v) err = %v", rhs, err)
		}
	}
	ns := vm.Heap.Alloc(&Obj{Kind: KindNamespace})
	if _, err := vm.InstanceOf(NumVal(1), ObjVal(ns)); err == nil {
		t.Fatalf("InstanceOf(_, namespace) should fail")
	}
	// Callable without prototype object.
	noProto := vm.NewNative("np", 0, func(*VM, Value, []Value) (Value, error) { return UndefVal(), nil })
	vm.Define(noProto, vm.Names.Prototype, NumVal(1))
	if _, err := vm.InstanceOf(ObjVal(vm.NewOrdinary()), ObjVal(noProto)); err == nil || !strings.Contains(err.Error(), "no 'prototype'") {
		t.Fatalf("InstanceOf(no prototype) err = %v", err)
	}

	// Primitive LHS and namespace LHS are never instances.
	for _, lhs := range []Value{NumVal(1), vm.NewString("s"), NullVal(), ObjVal(ns)} {
		if ok, err := vm.InstanceOf(lhs, ObjVal(ctor)); err != nil || ok {
			t.Fatalf("InstanceOf(%v, C) = (%v, %v)", lhs, ok, err)
		}
	}
	// Direct and indirect prototype match.
	direct := vm.Heap.Alloc(&Obj{Kind: KindOrdinary, Proto: protoObj})
	indirect := vm.Heap.Alloc(&Obj{Kind: KindOrdinary, Proto: direct})
	for _, id := range []ID{direct, indirect} {
		if ok, err := vm.InstanceOf(ObjVal(id), ObjVal(ctor)); err != nil || !ok {
			t.Fatalf("InstanceOf(match) = (%v, %v)", ok, err)
		}
	}
	// The prototype object itself is not an instance; nor is an unrelated chain.
	if ok, err := vm.InstanceOf(ObjVal(protoObj), ObjVal(ctor)); err != nil || ok {
		t.Fatalf("InstanceOf(proto itself) = (%v, %v)", ok, err)
	}
	orphan := vm.Heap.Alloc(&Obj{Kind: KindOrdinary})
	if ok, err := vm.InstanceOf(ObjVal(orphan), ObjVal(ctor)); err != nil || ok {
		t.Fatalf("InstanceOf(orphan) = (%v, %v)", ok, err)
	}
}

func TestArrayLenDefineOtherAndUnsparse(t *testing.T) {
	vm := NewVM()
	if n := vm.ArrayLen(vm.NewOrdinary()); n != 0 {
		t.Fatalf("ArrayLen(ordinary) = %d", n)
	}
	// Sparse array missing or with non-numeric length property.
	sp := vm.Heap.Alloc(&Obj{Kind: KindArray, Flags: ObjSparse})
	if n := vm.ArrayLen(sp); n != 0 {
		t.Fatalf("ArrayLen(sparse, no length) = %d", n)
	}
	vm.Heap.Get(sp).Props.Insert(vm.Names.Length, vm.NewString("3"), 0)
	if n := vm.ArrayLen(sp); n != 0 {
		t.Fatalf("ArrayLen(sparse, string length) = %d", n)
	}

	// defineOther: overwrite, append, write past end, sparse, and non-index keys.
	arr := vm.NewArray([]Value{NumVal(0), NumVal(1)})
	vm.Define(arr, vm.Atoms.Intern("0"), NumVal(100))
	vm.Define(arr, vm.Atoms.Intern("2"), NumVal(2))
	vm.Define(arr, vm.Atoms.Intern("5"), NumVal(5))
	o := vm.Heap.Get(arr)
	if len(o.Items) != 6 || o.Items[0].Num != 100 || o.Items[2].Num != 2 || o.Items[3].Tag != TagUninit || o.Items[5].Num != 5 {
		t.Fatalf("defineOther dense items = %v", o.Items)
	}
	vm.Define(arr, vm.Atoms.Intern("foo"), NumVal(7))
	if vm.GetObj(arr, vm.Atoms.Intern("foo")).Num != 7 || vm.ArrayLen(arr) != 6 {
		t.Fatalf("defineOther named prop on array failed")
	}
	far := vm.Atoms.Intern(strconv.Itoa(MaxArrayLen))
	vm.Define(arr, far, NumVal(9))
	if o.Flags&ObjSparse == 0 || vm.ArrayLen(arr) != MaxArrayLen+1 {
		t.Fatalf("defineOther far index should go sparse, len=%d", vm.ArrayLen(arr))
	}
	// Once sparse, even small past-end indices go to props; lower index does not shrink length.
	vm.Define(arr, vm.Atoms.Intern("7"), NumVal(70))
	if len(o.Items) != 6 || vm.ArrayLen(arr) != MaxArrayLen+1 {
		t.Fatalf("sparse defineOther: items=%d len=%d", len(o.Items), vm.ArrayLen(arr))
	}
	// Overwrite an in-range dense slot of a sparse array.
	vm.Define(arr, vm.Atoms.Intern("1"), NumVal(11))
	if o.Items[1].Num != 11 {
		t.Fatalf("sparse in-range overwrite failed")
	}
	// Non-array, non-ordinary: defineOther stores a field.
	errObj := vm.Heap.Alloc(&Obj{Kind: KindError})
	vm.Define(errObj, vm.Atoms.Intern("0"), NumVal(1))
	if vm.GetObj(errObj, vm.Atoms.Intern("0")).Num != 1 {
		t.Fatalf("defineOther on error failed")
	}

	// writePastEnd on non-array is a no-op.
	plain := vm.NewOrdinary()
	vm.writePastEnd(plain, 3, NumVal(1))
	if len(vm.Heap.Get(plain).Items) != 0 {
		t.Fatalf("writePastEnd(non-array) should be a no-op")
	}

	// unsparse: grow with tail entries beyond n dropped.
	vm.unsparse(arr, 10)
	if o.Flags&ObjSparse != 0 || len(o.Items) != 10 || o.Items[7].Num != 70 || o.Items[1].Num != 11 {
		t.Fatalf("unsparse(grow) items=%v", o.Items)
	}
	if vm.HasOwn(arr, far) || o.Props.Find(vm.Names.Length) >= 0 {
		t.Fatalf("unsparse should remove index and length props")
	}
	if vm.GetObj(arr, vm.Atoms.Intern("foo")).Num != 7 {
		t.Fatalf("unsparse should keep non-index props")
	}
	// unsparse: shrink.
	vm.sparseSet(arr, vm.Atoms.Intern("20"), 20, NumVal(20))
	vm.unsparse(arr, 3)
	if len(o.Items) != 3 || o.Items[0].Num != 100 {
		t.Fatalf("unsparse(shrink) items=%v", o.Items)
	}
	// unsparse on non-array clears flag and index props only.
	fake := vm.Heap.Alloc(&Obj{Kind: KindOrdinary, Flags: ObjSparse})
	vm.Heap.Get(fake).Props.Insert(vm.Atoms.Intern("4"), NumVal(4), PropDefault)
	vm.Heap.Get(fake).Props.Insert(vm.Names.Length, NumVal(5), 0)
	vm.Heap.Get(fake).Props.Insert(vm.Atoms.Intern("keep"), NumVal(1), PropDefault)
	if err := vm.Densify(fake); err != nil {
		t.Fatalf("Densify(non-array) = %v", err)
	}
	fo := vm.Heap.Get(fake)
	if fo.Flags&ObjSparse != 0 || len(fo.Items) != 0 || fo.Props.Find(vm.Atoms.Intern("4")) >= 0 || fo.Props.Find(vm.Atoms.Intern("keep")) < 0 {
		t.Fatalf("Densify(non-array) result unexpected: %+v", fo.Props.Items)
	}
	// Densify rejects over-long sparse arrays and is a no-op for dense ones.
	huge := vm.NewArray(nil)
	vm.Define(huge, far, NumVal(1))
	if err := vm.Densify(huge); err == nil {
		t.Fatalf("Densify(huge) should fail")
	}
	if err := vm.Densify(vm.NewArray(nil)); err != nil {
		t.Fatalf("Densify(dense) = %v", err)
	}
}

// TestConvertErrorPaths covers conversion, operator, and loose-equality error paths.
func TestConvertErrorPaths(t *testing.T) {
	vm := NewVM()

	// DataOperand on data vs opaque operands.
	for _, v := range []Value{NumVal(1), vm.NewString("s"), UndefVal(), ObjVal(vm.NewOrdinary()), ObjVal(vm.NewArray(nil))} {
		if err := vm.DataOperand(v, "msg"); err != nil {
			t.Fatalf("DataOperand(%v) = %v", v, err)
		}
	}
	fn := constFn(vm, NumVal(1))
	for _, v := range []Value{fn, ObjVal(vm.NewPromise())} {
		if err := vm.DataOperand(v, "Unary needs data."); err == nil || !strings.Contains(err.Error(), "Unary needs data.") {
			t.Fatalf("DataOperand(opaque %v) = %v", v, err)
		}
	}

	// Add: opaque operand rejected.
	if _, err := vm.Add(fn, NumVal(1)); err == nil {
		t.Fatalf("Add(fn, 1) should fail")
	}
	// Add: Symbol mixing.
	if _, err := vm.Add(NumVal(1), SymVal(SymIterator)); err == nil {
		t.Fatalf("Add(1, sym) should fail")
	}
	if _, err := vm.Add(SymVal(SymIterator), NumVal(1)); err == nil {
		t.Fatalf("Add(sym, 1) should fail")
	}
	if _, err := vm.Add(vm.NewString("a"), SymVal(SymIterator)); err == nil || !strings.Contains(err.Error(), "symbol") {
		t.Fatalf("Add(str, sym) err = %v", err)
	}
	// Add: BigInt mixing and BigInt sum.
	if _, err := vm.Add(bigOf(vm, 1), NumVal(1)); err == nil || !strings.Contains(err.Error(), "BigInt") {
		t.Fatalf("Add(1n, 1) err = %v", err)
	}
	if _, err := vm.Add(BoolVal(true), bigOf(vm, 1)); err == nil {
		t.Fatalf("Add(true, 1n) should fail")
	}
	if v, err := vm.Add(bigOf(vm, 2), bigOf(vm, 3)); err != nil || vm.Heap.BigInts[v.ID].Int64() != 5 {
		t.Fatalf("Add(2n, 3n) = (%v, %v)", v, err)
	}
	if v, err := vm.Add(bigOf(vm, 2), vm.NewString("x")); err != nil || textOf(vm, v) != "2x" {
		t.Fatalf("Add(2n, 'x') = (%v, %v)", v, err)
	}
	if v, err := vm.Add(BoolVal(true), NullVal()); err != nil || v.Num != 1 {
		t.Fatalf("Add(true, null) = (%v, %v)", v, err)
	}
	// Add: ToPrimitive errors on either side.
	badLeft := vm.NewOrdinary()
	vm.Define(badLeft, vm.Names.ValueOf, throwFn(vm, NumVal(21)))
	if _, err := vm.Add(ObjVal(badLeft), NumVal(1)); err == nil || thrownVal(t, err).Num != 21 {
		t.Fatalf("Add(bad, 1) err = %v", err)
	}
	if _, err := vm.Add(NumVal(1), ObjVal(badLeft)); err == nil || thrownVal(t, err).Num != 21 {
		t.Fatalf("Add(1, bad) err = %v", err)
	}

	// PrimitiveOf: namespace passthrough, toPrimitive getter error, valueOf getter error,
	// valueOf throws, both methods return objects.
	ns := vm.Heap.Alloc(&Obj{Kind: KindNamespace})
	if p, err := vm.PrimitiveOf(ObjVal(ns), HintNumber); err != nil || p.ID != ns {
		t.Fatalf("PrimitiveOf(namespace) = (%v, %v)", p, err)
	}
	tpGetter := vm.NewOrdinary()
	defineAccessor(vm, tpGetter, SymToPrimitive, throwFn(vm, NumVal(31)), UndefVal())
	if _, err := vm.PrimitiveOf(ObjVal(tpGetter), HintDefault); err == nil || thrownVal(t, err).Num != 31 {
		t.Fatalf("PrimitiveOf(toPrimitive getter throws) err = %v", err)
	}
	voGetter := vm.NewOrdinary()
	defineAccessor(vm, voGetter, vm.Names.ValueOf, throwFn(vm, NumVal(32)), UndefVal())
	if _, err := vm.PrimitiveOf(ObjVal(voGetter), HintNumber); err == nil || thrownVal(t, err).Num != 32 {
		t.Fatalf("PrimitiveOf(valueOf getter throws) err = %v", err)
	}
	tsThrow := vm.NewOrdinary()
	vm.Define(tsThrow, vm.Names.ToString, throwFn(vm, NumVal(33)))
	if _, err := vm.PrimitiveOf(ObjVal(tsThrow), HintString); err == nil || thrownVal(t, err).Num != 33 {
		t.Fatalf("PrimitiveOf(toString throws) err = %v", err)
	}
	tpThrow := vm.NewOrdinary()
	vm.Define(tpThrow, SymToPrimitive, throwFn(vm, NumVal(34)))
	if _, err := vm.PrimitiveOf(ObjVal(tpThrow), HintNumber); err == nil || thrownVal(t, err).Num != 34 {
		t.Fatalf("PrimitiveOf(toPrimitive throws) err = %v", err)
	}
	var gotHint string
	hinted := vm.NewOrdinary()
	vm.Define(hinted, SymToPrimitive, fnVal(vm, "tp", func(vm *VM, _ Value, args []Value) (Value, error) {
		gotHint = textOf(vm, args[0])
		return NumVal(1), nil
	}))
	for _, h := range []Hint{HintDefault, HintNumber, HintString} {
		if _, err := vm.PrimitiveOf(ObjVal(hinted), h); err != nil || gotHint != h.Name() {
			t.Fatalf("PrimitiveOf hint %v passed %q (%v)", h, gotHint, err)
		}
	}
	objsOnly := vm.Heap.Alloc(&Obj{Kind: KindOrdinary})
	vm.Define(objsOnly, vm.Names.ValueOf, constFn(vm, ObjVal(vm.NewOrdinary())))
	vm.Define(objsOnly, vm.Names.ToString, constFn(vm, ObjVal(vm.NewOrdinary())))
	if _, err := vm.PrimitiveOf(ObjVal(objsOnly), HintDefault); err == nil || !strings.Contains(err.Error(), "Cannot convert object") {
		t.Fatalf("PrimitiveOf(objects only) err = %v", err)
	}
	noMethods := vm.Heap.Alloc(&Obj{Kind: KindOrdinary})
	vm.Define(noMethods, vm.Names.ValueOf, NumVal(1))
	if _, err := vm.PrimitiveOf(ObjVal(noMethods), HintNumber); err == nil {
		t.Fatalf("PrimitiveOf(non-callable methods) should fail")
	}

	// LooseEq edge cases.
	type leCase struct {
		a, b Value
		want bool
	}
	numObj := vm.NewOrdinary()
	vm.Define(numObj, vm.Names.ValueOf, constFn(vm, NumVal(5)))
	objObj := vm.NewOrdinary()
	vm.Define(objObj, SymToPrimitive, fnVal(vm, "tp", func(*VM, Value, []Value) (Value, error) { return NumVal(0), nil }))
	cases := []leCase{
		{UndefVal(), NullVal(), true},
		{NullVal(), NumVal(0), false},
		{NumVal(0), UndefVal(), false},
		{NumVal(1), vm.NewString("1"), true},
		{vm.NewString(" 2 "), NumVal(2), true},
		{vm.NewString("a"), vm.NewString("a"), true},
		{BoolVal(true), NumVal(1), true},
		{vm.NewString("0"), BoolVal(false), true},
		{BoolVal(true), vm.NewString("x"), false},
		{NumVal(1), BoolVal(true), true},
		{bigOf(vm, 5), NumVal(5), true},
		{vm.NewString("5"), bigOf(vm, 5), true},
		{bigOf(vm, 5), NumVal(5.5), false},
		{ObjVal(numObj), NumVal(5), true},
		{bigOf(vm, 5), ObjVal(numObj), true},
		{ObjVal(numObj), SymVal(SymIterator), false},
		{ObjVal(objObj), ObjVal(objObj), true},
		{ObjVal(objObj), ObjVal(numObj), false},
		{fn, vm.NewString("x"), false},
		{NumVal(1), fn, false},
		{SymVal(SymIterator), SymVal(SymIterator), true},
		{NumVal(math.NaN()), NumVal(math.NaN()), false},
	}
	for i, c := range cases {
		if got, err := vm.LooseEq(c.a, c.b); err != nil || got != c.want {
			t.Fatalf("case %d LooseEq(%v, %v) = (%v, %v), want %v", i, c.a, c.b, got, err, c.want)
		}
	}
	if _, err := vm.LooseEq(ObjVal(badLeft), NumVal(1)); err == nil || thrownVal(t, err).Num != 21 {
		t.Fatalf("LooseEq(bad, 1) err = %v", err)
	}
	if _, err := vm.LooseEq(vm.NewString("1"), ObjVal(badLeft)); err == nil || thrownVal(t, err).Num != 21 {
		t.Fatalf("LooseEq('1', bad) err = %v", err)
	}
	if _, err := vm.LooseEq(BoolVal(true), ObjVal(badLeft)); err == nil {
		t.Fatalf("LooseEq(true, bad) should fail")
	}
}

// TestIterErrorPaths verifies error propagation across sync and async iterator protocols.
func TestIterErrorPaths(t *testing.T) {
	vm := NewVM()
	goErr := errors.New("host failure")

	// IterResultParts: non-object result names the request kind.
	for kind, name := range map[uint8]string{ReqNext: "next", ReqReturn: "return", ReqThrow: "throw"} {
		if _, _, err := vm.IterResultParts(NumVal(1), kind); err == nil || !strings.Contains(err.Error(), "Iterator "+name+"() result must be an object") {
			t.Fatalf("IterResultParts(non-object, %s) err = %v", name, err)
		}
	}
	// Getter errors for done and value.
	doneBad := vm.NewOrdinary()
	defineAccessor(vm, doneBad, vm.Names.Done, throwFn(vm, NumVal(41)), UndefVal())
	if _, _, err := vm.IterResultParts(ObjVal(doneBad), ReqNext); err == nil || thrownVal(t, err).Num != 41 {
		t.Fatalf("IterResultParts(done throws) err = %v", err)
	}
	valueBad := vm.NewOrdinary()
	vm.Define(valueBad, vm.Names.Done, BoolVal(true))
	defineAccessor(vm, valueBad, vm.Names.Value, throwFn(vm, NumVal(42)), UndefVal())
	if _, _, err := vm.IterResultParts(ObjVal(valueBad), ReqNext); err == nil || thrownVal(t, err).Num != 42 {
		t.Fatalf("IterResultParts(value throws) err = %v", err)
	}
	// Success with accessor getter returning values and inherited done.
	resProto := vm.NewOrdinary()
	vm.Define(resProto, vm.Names.Done, NumVal(1))
	okRes := vm.Heap.Alloc(&Obj{Kind: KindOrdinary, Proto: resProto})
	defineAccessor(vm, okRes, vm.Names.Value, constFn(vm, NumVal(5)), UndefVal())
	if v, done, err := vm.IterResultParts(ObjVal(okRes), ReqNext); err != nil || !done || v.Num != 5 {
		t.Fatalf("IterResultParts(ok) = (%v, %v, %v)", v, done, err)
	}
	// Accessor with no getter reads undefined.
	noGet := vm.NewOrdinary()
	defineAccessor(vm, noGet, vm.Names.Value, UndefVal(), UndefVal())
	if v, done, err := vm.IterResultParts(ObjVal(noGet), ReqNext); err != nil || done || v.Tag != TagUndef {
		t.Fatalf("IterResultParts(no getter) = (%v, %v, %v)", v, done, err)
	}

	// GetAsyncIterator: non-iterable, sync iterator method throws, result not object,
	// next getter throws.
	if _, err := vm.GetAsyncIterator(NumVal(1), IterForAwait, 0); err == nil {
		t.Fatalf("GetAsyncIterator(1) should fail")
	}
	if _, err := vm.GetAsyncIterator(ObjVal(vm.NewOrdinary()), IterForAwait, 0); err == nil {
		t.Fatalf("GetAsyncIterator({}) should fail")
	}
	syncThrows := vm.NewOrdinary()
	vm.Define(syncThrows, SymIterator, throwFn(vm, NumVal(51)))
	if _, err := vm.GetAsyncIterator(ObjVal(syncThrows), IterForAwait, 0); err == nil || thrownVal(t, err).Num != 51 {
		t.Fatalf("GetAsyncIterator(sync iterator throws) err = %v", err)
	}
	syncPrim := vm.NewOrdinary()
	vm.Define(syncPrim, SymIterator, constFn(vm, NumVal(1)))
	if _, err := vm.GetAsyncIterator(ObjVal(syncPrim), IterForAwait, 0); err == nil {
		t.Fatalf("GetAsyncIterator(sync iterator returns primitive) should fail")
	}
	asyncThrows := vm.NewOrdinary()
	vm.Define(asyncThrows, SymAsyncIterator, throwFn(vm, NumVal(52)))
	if _, err := vm.GetAsyncIterator(ObjVal(asyncThrows), IterForAwait, 0); err == nil || thrownVal(t, err).Num != 52 {
		t.Fatalf("GetAsyncIterator(async method throws) err = %v", err)
	}
	nextGetterIt := vm.NewOrdinary()
	defineAccessor(vm, nextGetterIt, vm.Names.Next, throwFn(vm, NumVal(53)), UndefVal())
	nextGetterIterable := vm.NewOrdinary()
	vm.Define(nextGetterIterable, SymIterator, constFn(vm, ObjVal(nextGetterIt)))
	if _, err := vm.GetAsyncIterator(ObjVal(nextGetterIterable), IterForAwait, 0); err == nil || thrownVal(t, err).Num != 53 {
		t.Fatalf("GetAsyncIterator(next getter throws) err = %v", err)
	}

	// asyncFromSyncCall paths via an adapter over a custom sync iterator.
	var resolved, rejected []Value
	vm.Hooks.ResolvePromise = func(_ *VM, _ ID, v Value) { resolved = append(resolved, v) }
	vm.Hooks.RejectPromise = func(_ *VM, _ ID, v Value) { rejected = append(rejected, v) }
	adapt := func(it ID) Value {
		t.Helper()
		iterable := vm.NewOrdinary()
		vm.Define(iterable, SymIterator, constFn(vm, ObjVal(it)))
		a, err := vm.GetAsyncIterator(ObjVal(iterable), IterForAwait, 0)
		if err != nil || vm.Heap.Get(a.ID).Kind != KindAsyncFromSync {
			t.Fatalf("GetAsyncIterator(adapter) = (%v, %v)", a, err)
		}
		return a
	}
	reset := func() { resolved, rejected = nil, nil }

	// next(): plain Go error propagates; thrown error rejects.
	goNext := vm.NewOrdinary()
	vm.Define(goNext, vm.Names.Next, fnVal(vm, "next", func(*VM, Value, []Value) (Value, error) { return Value{}, goErr }))
	if _, called, err := vm.DelegateCall(adapt(goNext), ReqNext, nil, UndefVal(), 0); !errors.Is(err, goErr) || called {
		t.Fatalf("adapter next go error = (%v, %v)", called, err)
	}
	reset()
	thNext := vm.NewOrdinary()
	vm.Define(thNext, vm.Names.Next, throwFn(vm, NumVal(61)))
	if _, called, err := vm.DelegateCall(adapt(thNext), ReqNext, nil, UndefVal(), 0); err != nil || !called || len(rejected) != 1 || rejected[0].Num != 61 {
		t.Fatalf("adapter next thrown = (%v, %v, %v)", called, err, rejected)
	}

	// return()/throw() getter error propagates.
	retGetter := vm.NewOrdinary()
	vm.Define(retGetter, vm.Names.Next, constFn(vm, ObjVal(vm.iterResult(UndefVal(), true).ID)))
	defineAccessor(vm, retGetter, vm.Names.Return, throwFn(vm, NumVal(62)), UndefVal())
	if _, _, err := vm.DelegateCall(adapt(retGetter), ReqReturn, nil, UndefVal(), 0); err == nil || thrownVal(t, err).Num != 62 {
		t.Fatalf("adapter return getter err = %v", err)
	}

	// return() missing: resolves with the argument as done.
	reset()
	plainIt := vm.NewOrdinary()
	vm.Define(plainIt, vm.Names.Next, constFn(vm, NumVal(0)))
	arg := NumVal(7)
	if _, called, err := vm.DelegateCall(adapt(plainIt), ReqReturn, &arg, UndefVal(), 0); err != nil || !called || len(resolved) != 1 || vm.GetObj(resolved[0].ID, vm.Names.Value).Num != 7 {
		t.Fatalf("adapter missing return = (%v, %v, %v)", called, err, resolved)
	}

	// throw() missing: IterClose plain error propagates; IterClose thrown error rejects;
	// clean close rejects with TypeError.
	closeGo := vm.NewOrdinary()
	vm.Define(closeGo, vm.Names.Next, constFn(vm, NumVal(0)))
	vm.Define(closeGo, vm.Names.Return, fnVal(vm, "return", func(*VM, Value, []Value) (Value, error) { return Value{}, goErr }))
	if _, _, err := vm.DelegateCall(adapt(closeGo), ReqThrow, &arg, UndefVal(), 0); !errors.Is(err, goErr) {
		t.Fatalf("adapter throw close go err = %v", err)
	}
	reset()
	closeTh := vm.NewOrdinary()
	vm.Define(closeTh, vm.Names.Next, constFn(vm, NumVal(0)))
	vm.Define(closeTh, vm.Names.Return, throwFn(vm, NumVal(63)))
	if _, _, err := vm.DelegateCall(adapt(closeTh), ReqThrow, &arg, UndefVal(), 0); err != nil || len(rejected) != 1 || rejected[0].Num != 63 {
		t.Fatalf("adapter throw close thrown = (%v, %v)", err, rejected)
	}
	reset()
	if _, _, err := vm.DelegateCall(adapt(plainIt), ReqThrow, &arg, UndefVal(), 0); err != nil || len(rejected) != 1 || !strings.Contains(vm.ErrorText(rejected[0]), "throw() method") {
		t.Fatalf("adapter throw missing = (%v, %v)", err, rejected)
	}

	// return() present: Go error propagates, thrown rejects, bad result (Go vs thrown), success.
	mk := func(ret Value) ID {
		it := vm.NewOrdinary()
		vm.Define(it, vm.Names.Next, constFn(vm, NumVal(0)))
		vm.Define(it, vm.Names.Return, ret)
		return it
	}
	if _, _, err := vm.DelegateCall(adapt(mk(fnVal(vm, "r", func(*VM, Value, []Value) (Value, error) { return Value{}, goErr }))), ReqReturn, nil, UndefVal(), 0); !errors.Is(err, goErr) {
		t.Fatalf("adapter return go err = %v", err)
	}
	reset()
	if _, _, err := vm.DelegateCall(adapt(mk(throwFn(vm, NumVal(64)))), ReqReturn, &arg, UndefVal(), 0); err != nil || len(rejected) != 1 || rejected[0].Num != 64 {
		t.Fatalf("adapter return thrown = (%v, %v)", err, rejected)
	}
	reset()
	if _, _, err := vm.DelegateCall(adapt(mk(constFn(vm, NumVal(1)))), ReqReturn, nil, UndefVal(), 0); err != nil || len(rejected) != 1 {
		t.Fatalf("adapter return non-object result = (%v, %v)", err, rejected)
	}
	goDone := vm.NewOrdinary()
	defineAccessor(vm, goDone, vm.Names.Done, fnVal(vm, "d", func(*VM, Value, []Value) (Value, error) { return Value{}, goErr }), UndefVal())
	if _, _, err := vm.DelegateCall(adapt(mk(constFn(vm, ObjVal(goDone)))), ReqReturn, nil, UndefVal(), 0); !errors.Is(err, goErr) {
		t.Fatalf("adapter return result getter go err = %v", err)
	}
	reset()
	if _, _, err := vm.DelegateCall(adapt(mk(constFn(vm, vm.iterResult(NumVal(3), true)))), ReqReturn, nil, UndefVal(), 0); err != nil || len(resolved) != 1 || vm.GetObj(resolved[0].ID, vm.Names.Value).Num != 3 {
		t.Fatalf("adapter return success = (%v, %v)", err, resolved)
	}

	// IterateToVec error paths: non-iterable, iterator throws, next throws, huge sparse array.
	if _, err := vm.IterateToVec(NumVal(1)); err == nil {
		t.Fatalf("IterateToVec(1) should fail")
	}
	if _, err := vm.IterateToVec(ObjVal(syncThrows)); err == nil || thrownVal(t, err).Num != 51 {
		t.Fatalf("IterateToVec(iterator throws) err = %v", err)
	}
	nextThrowsIterable := vm.NewOrdinary()
	vm.Define(nextThrowsIterable, SymIterator, constFn(vm, ObjVal(thNext)))
	if _, err := vm.IterateToVec(ObjVal(nextThrowsIterable)); err == nil || thrownVal(t, err).Num != 61 {
		t.Fatalf("IterateToVec(next throws) err = %v", err)
	}
	badResIt := vm.NewOrdinary()
	vm.Define(badResIt, vm.Names.Next, constFn(vm, NumVal(1)))
	badResIterable := vm.NewOrdinary()
	vm.Define(badResIterable, SymIterator, constFn(vm, ObjVal(badResIt)))
	if _, err := vm.IterateToVec(ObjVal(badResIterable)); err == nil {
		t.Fatalf("IterateToVec(non-object result) should fail")
	}
	huge := vm.NewArray(nil)
	vm.Define(huge, vm.Atoms.Intern(strconv.Itoa(MaxArrayLen)), NumVal(1))
	if _, err := vm.IterateToVec(ObjVal(huge)); err == nil || !strings.Contains(err.Error(), "Invalid array length") {
		t.Fatalf("IterateToVec(huge sparse) err = %v", err)
	}
	small := vm.NewArray([]Value{NumVal(1)})
	vm.Define(small, vm.Atoms.Intern(strconv.Itoa(MaxArrayLen-1)), NumVal(2))
	vm.unsparse(small, 3) // keep the test fast: densify to a small prefix
	vm.sparseSet(small, vm.Atoms.Intern("4"), 4, NumVal(4))
	if got, err := vm.IterateToVec(ObjVal(small)); err != nil || len(got) != 5 || got[0].Num != 1 || got[3].Tag != TagUndef || got[4].Num != 4 {
		t.Fatalf("IterateToVec(small sparse) = (%v, %v)", got, err)
	}
}
