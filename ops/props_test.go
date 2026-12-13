package ops

import (
	"math/big"
	"strings"
	"testing"
)

func TestPropertyGetSetDeleteAndPrototypes(t *testing.T) {
	vm := NewVM()
	parent := vm.NewOrdinary()
	child := vm.Heap.Alloc(&Obj{Kind: KindOrdinary, Proto: parent})

	kA := vm.Atoms.Intern("a")
	kB := vm.Atoms.Intern("b")
	kHidden := vm.Atoms.Intern("hidden")

	vm.Define(parent, kA, NumVal(10))
	vm.Define(child, kB, NumVal(20))
	vm.DefineHidden(child, kHidden, NumVal(30))

	// Inherited read and own read.
	gotA, err := vm.Get(ObjVal(child), kA)
	if err != nil || gotA.Num != 10 {
		t.Fatalf("Get inherited a = (%v, %v), want 10", gotA, err)
	}
	gotB, err := vm.Get(ObjVal(child), kB)
	if err != nil || gotB.Num != 20 {
		t.Fatalf("Get own b = (%v, %v), want 20", gotB, err)
	}
	if !vm.HasOwn(child, kB) || vm.HasOwn(child, kA) || !vm.HasKey(child, kA) {
		t.Fatalf("HasOwn/HasKey mismatch on prototype chain")
	}

	// Set shadows parent property on child.
	if err := vm.Set(ObjVal(child), kA, NumVal(99)); err != nil {
		t.Fatalf("Set child.a failed: %v", err)
	}
	if vm.GetObj(child, kA).Num != 99 || vm.GetObj(parent, kA).Num != 10 {
		t.Fatalf("shadowing write mutated parent or missed child")
	}

	// Delete removes own property, exposing parent again.
	ok, err := vm.Delete(ObjVal(child), kA)
	if err != nil || !ok {
		t.Fatalf("Delete child.a = (%v, %v), want (true, nil)", ok, err)
	}
	if vm.GetObj(child, kA).Num != 10 {
		t.Fatalf("after Delete child.a, expected inherited 10")
	}

	// Non-extensible and frozen object enforcement.
	vm.Heap.Get(child).Flags |= ObjNonExtensible
	kNew := vm.Atoms.Intern("extra")
	if err := vm.SetObj(child, kNew, NumVal(1)); err == nil || !strings.Contains(err.Error(), "not extensible") {
		t.Fatalf("expected not extensible error, got %v", err)
	}
	vm.Heap.Get(child).Flags |= ObjFrozen
	if err := vm.SetObj(child, kB, NumVal(2)); err == nil || !strings.Contains(err.Error(), "read only") {
		t.Fatalf("expected read only error, got %v", err)
	}
	if _, err := vm.Delete(ObjVal(child), kB); err == nil || !strings.Contains(err.Error(), "Cannot delete") {
		t.Fatalf("expected delete refusal on frozen object, got %v", err)
	}
}

func TestGetDestructuredAndPromiseReads(t *testing.T) {
	vm := NewVM()
	p := vm.NewPromise()
	kFoo := vm.Atoms.Intern("foo")
	kOwn := vm.Atoms.Intern("own")
	vm.Define(p, kOwn, NumVal(7))

	// Normal read of missing key on a Promise fails with unawaited error at SiteObject.
	_, err := vm.Get(ObjVal(p), kFoo)
	if err == nil {
		t.Fatalf("expected unawaited promise error")
	}
	te, ok := err.(*ThrownError)
	if !ok || te.Kind != DiagInvalidDataValue || te.Site != SiteObject {
		t.Fatalf("unexpected error metadata: %+v", te)
	}

	// Destructured read of missing key on a Promise returns undefined.
	got, err := vm.GetDestructured(ObjVal(p), kFoo)
	if err != nil || got.Tag != TagUndef {
		t.Fatalf("GetDestructured missing = (%v, %v), want undef", got, err)
	}
	gotElem, err := vm.GetElemDestructured(ObjVal(p), vm.NewString("foo"))
	if err != nil || gotElem.Tag != TagUndef {
		t.Fatalf("GetElemDestructured missing = (%v, %v), want undef", gotElem, err)
	}
	gotOwn, err := vm.GetDestructured(ObjVal(p), kOwn)
	if err != nil || gotOwn.Num != 7 {
		t.Fatalf("GetDestructured own = (%v, %v), want 7", gotOwn, err)
	}

	// Nullish read reports SiteObject.
	_, err = vm.Get(NullVal(), kFoo)
	if err == nil || !strings.Contains(err.Error(), "null") {
		t.Fatalf("expected null read error, got %v", err)
	}
	_, err = vm.GetElem(UndefVal(), vm.NewString("bar"))
	if err == nil || !strings.Contains(err.Error(), "undefined") {
		t.Fatalf("expected undefined elem read error, got %v", err)
	}
}

func TestStringPrimitiveAndHostItemAccess(t *testing.T) {
	vm := NewVM()
	s := vm.NewString("hi😀")

	// UTF-16 length: 'h'(1) + 'i'(1) + '😀'(2) = 4.
	ln, err := vm.Get(s, vm.Names.Length)
	if err != nil || ln.Num != 4 {
		t.Fatalf("string length = (%v, %v), want 4", ln, err)
	}
	c1, err := vm.GetElem(s, NumVal(1))
	if err != nil || vm.Atoms.Get(c1.Str) != "i" {
		t.Fatalf("string[1] = (%v, %v), want 'i'", c1, err)
	}
	oob, err := vm.GetElem(s, NumVal(99))
	if err != nil || oob.Tag != TagUndef {
		t.Fatalf("string[99] = (%v, %v), want undef", oob, err)
	}
	if err := vm.Set(s, vm.Names.Length, NumVal(2)); err == nil {
		t.Fatalf("expected error assigning string.length")
	}

	// HostItems object delegates missing keys to get/set/delete hooks.
	var lastGet, lastSet, lastDel string
	var lastComputed bool
	getHook := vm.NewNative("get", 2, func(vm *VM, _ Value, args []Value) (Value, error) {
		lastGet = vm.Atoms.Get(args[0].Str)
		lastComputed = args[1].Bool
		return NumVal(42), nil
	})
	setHook := vm.NewNative("set", 3, func(vm *VM, _ Value, args []Value) (Value, error) {
		lastSet = vm.Atoms.Get(args[0].Str)
		lastComputed = args[2].Bool
		return UndefVal(), nil
	})
	delHook := vm.NewNative("del", 2, func(vm *VM, _ Value, args []Value) (Value, error) {
		lastDel = vm.Atoms.Get(args[0].Str)
		return BoolVal(true), nil
	})
	host := vm.Heap.Alloc(&Obj{
		Kind:      KindHostItems,
		Proto:     vm.Realm.ObjectProto,
		HostHooks: [3]Value{ObjVal(getHook), ObjVal(setHook), ObjVal(delHook)},
	})
	kItem := vm.Atoms.Intern("item")
	val, err := vm.Get(ObjVal(host), kItem)
	if err != nil || val.Num != 42 || lastGet != "item" || lastComputed {
		t.Fatalf("host get = (%v, %v, %q, %v)", val, err, lastGet, lastComputed)
	}
	if err := vm.SetElem(ObjVal(host), vm.NewString("item"), NumVal(9)); err != nil || lastSet != "item" || !lastComputed {
		t.Fatalf("host set = (%v, %q, %v)", err, lastSet, lastComputed)
	}
	ok, err := vm.Delete(ObjVal(host), kItem)
	if err != nil || !ok || lastDel != "item" {
		t.Fatalf("host delete = (%v, %v, %q)", ok, err, lastDel)
	}
}

func TestArraysSparseDenseAndTypedBytes(t *testing.T) {
	vm := NewVM()
	arr := vm.NewArray([]Value{NumVal(1), UninitVal(), NumVal(3)})
	if vm.ArrayLen(arr) != 3 {
		t.Fatalf("ArrayLen = %d, want 3", vm.ArrayLen(arr))
	}

	// WithoutHoles replaces Uninit with Undef.
	dense := WithoutHoles(vm.Heap.Get(arr).Items)
	if len(dense) != 3 || dense[1].Tag != TagUndef || dense[2].Num != 3 {
		t.Fatalf("WithoutHoles = %+v", dense)
	}

	// Hole read falls back to prototype; HasProperty does not inherit holes.
	vm.Define(vm.Realm.ArrayProto, vm.Atoms.Intern("1"), NumVal(99))
	defer vm.Heap.Get(vm.Realm.ArrayProto).Props.Remove(vm.Atoms.Intern("1"))
	v1, err := vm.GetElem(ObjVal(arr), NumVal(1))
	if err != nil || v1.Num != 99 {
		t.Fatalf("hole read = (%v, %v), want 99", v1, err)
	}
	has1, err := vm.HasProperty(ObjVal(arr), NumVal(1))
	if err != nil || has1 {
		t.Fatalf("HasProperty on hole = (%v, %v), want false", has1, err)
	}

	// Writing past MaxArrayLen makes array sparse.
	farIdx := MaxArrayLen + 5
	if err := vm.SetObj(arr, vm.Atoms.Intern("10000005"), NumVal(77)); err != nil {
		t.Fatalf("sparse set failed: %v", err)
	}
	if vm.ArrayLen(arr) != farIdx+1 {
		t.Fatalf("sparse ArrayLen = %d, want %d", vm.ArrayLen(arr), farIdx+1)
	}
	tail := vm.SparseTail(arr)
	if len(tail) != 1 || tail[0].Index != farIdx || tail[0].Val.Num != 77 {
		t.Fatalf("SparseTail = %+v", tail)
	}
	if err := vm.Densify(arr); err == nil {
		t.Fatalf("expected Densify range error when length > MaxArrayLen")
	}

	// Shrinking length unsparses the array back to dense storage.
	if err := vm.SetObj(arr, vm.Names.Length, NumVal(4)); err != nil {
		t.Fatalf("shrink length failed: %v", err)
	}
	if vm.Heap.Get(arr).Flags&ObjSparse != 0 || vm.ArrayLen(arr) != 4 {
		t.Fatalf("expected dense array of length 4 after shrink")
	}
	if err := vm.SetObj(arr, vm.Names.Length, NumVal(-1)); err == nil {
		t.Fatalf("expected RangeError for negative array length")
	}

	// Typed array (KindBytes) fast paths.
	bytesObj := vm.Heap.Alloc(&Obj{
		Kind:  KindBytes,
		Proto: vm.Realm.ObjectProto,
		Bytes: &BytesView{HasElements: true, Data: []float64{5, 6}},
	})
	if err := vm.SetElem(ObjVal(bytesObj), NumVal(1), NumVal(12)); err != nil {
		t.Fatalf("bytes SetElem failed: %v", err)
	}
	bv, err := vm.GetElem(ObjVal(bytesObj), NumVal(1))
	if err != nil || bv.Num != 12 {
		t.Fatalf("bytes GetElem = (%v, %v), want 12", bv, err)
	}
}

func TestCircularityChecks(t *testing.T) {
	vm := NewVM()
	a := vm.NewOrdinary()
	b := vm.NewOrdinary()
	c := vm.NewOrdinary()

	// Self-assignment is immediately rejected.
	if err := vm.CheckAssignment(ObjVal(a), ObjVal(a)); err == nil || !strings.Contains(err.Error(), "circular") {
		t.Fatalf("expected circular error for self-assignment, got %v", err)
	}

	// Build chain a -> b -> c, then attempt c.next = a.
	kNext := vm.Atoms.Intern("next")
	vm.Define(a, kNext, ObjVal(b))
	vm.Define(b, kNext, ObjVal(c))
	if err := vm.CheckAssignment(ObjVal(c), ObjVal(a)); err == nil || !strings.Contains(err.Error(), "circular") {
		t.Fatalf("expected circular error for transitive cycle, got %v", err)
	}

	// Array label check.
	arr := vm.NewArray(nil)
	if err := vm.CheckAssignment(ObjVal(arr), ObjVal(arr)); err == nil || !strings.Contains(err.Error(), "Array assignment result") {
		t.Fatalf("expected Array assignment result error, got %v", err)
	}

	// CheckAssignmentAt permits assignment when an accessor handles the key.
	setter := vm.NewNative("set", 1, func(_ *VM, _ Value, _ []Value) (Value, error) { return UndefVal(), nil })
	pair := vm.Heap.Alloc(&Obj{Kind: KindAccessorPair, SetFn: ObjVal(setter)})
	kAcc := vm.Atoms.Intern("acc")
	vm.Heap.Get(a).Flags |= ObjAccessors
	vm.Heap.Get(a).Props.Insert(kAcc, ObjVal(pair), PropAccessor|PropEnumerable)
	if err := vm.CheckAssignmentAt(ObjVal(a), kAcc, ObjVal(a)); err != nil {
		t.Fatalf("expected CheckAssignmentAt to allow accessor write, got %v", err)
	}
}

func TestOwnKeysEntriesCopyPropsForInAndInstanceOf(t *testing.T) {
	vm := NewVM()
	proto := vm.NewOrdinary()
	obj := vm.Heap.Alloc(&Obj{Kind: KindOrdinary, Proto: proto})

	kB := vm.Atoms.Intern("b")
	kA := vm.Atoms.Intern("a")
	k2 := vm.Atoms.Intern("2")
	k0 := vm.Atoms.Intern("0")
	kP := vm.Atoms.Intern("p")

	vm.Define(proto, kP, NumVal(100))
	vm.Define(proto, kA, NumVal(200)) // shadowed by obj.a
	vm.Define(obj, kB, NumVal(1))
	vm.Define(obj, k2, NumVal(2))
	vm.Define(obj, kA, NumVal(3))
	vm.Define(obj, k0, NumVal(4))
	vm.Define(obj, SymToStringTag, vm.NewString("Custom"))

	// OwnKeys orders integer indices ascending, then string keys in insertion order.
	keys := vm.OwnKeys(obj)
	gotNames := make([]string, len(keys))
	for i, k := range keys {
		gotNames[i] = vm.KeyText(k)
	}
	wantNames := []string{"0", "2", "b", "a"}
	if strings.Join(gotNames, ",") != strings.Join(wantNames, ",") {
		t.Fatalf("OwnKeys = %v, want %v", gotNames, wantNames)
	}

	entries := vm.OwnEntries(obj)
	if len(entries) != 4 || entries[0].Val.Num != 4 || entries[3].Val.Num != 3 {
		t.Fatalf("OwnEntries = %+v", entries)
	}
	symEntries := vm.OwnSymbolEntries(obj)
	if len(symEntries) != 1 || symEntries[0].Key != SymToStringTag {
		t.Fatalf("OwnSymbolEntries = %+v", symEntries)
	}

	// CopyProps copies string + symbol entries while honoring exclusions.
	dst := vm.NewOrdinary()
	if err := vm.CopyProps(dst, ObjVal(obj), []Atom{k2}); err != nil {
		t.Fatalf("CopyProps failed: %v", err)
	}
	if vm.HasOwn(dst, k2) || !vm.HasOwn(dst, k0) || !vm.HasOwn(dst, SymToStringTag) {
		t.Fatalf("CopyProps did not copy/exclude expected keys")
	}

	// ForInKeys walks prototype chain without duplicating shadowed keys.
	fi := vm.ForInKeys(ObjVal(obj))
	fiNames := make([]string, len(fi))
	for i, v := range fi {
		fiNames[i] = vm.Atoms.Get(v.Str)
	}
	if strings.Join(fiNames, ",") != "0,2,b,a,p" {
		t.Fatalf("ForInKeys = %v, want [0 2 b a p]", fiNames)
	}

	// InstanceOf checks constructor.prototype against object prototype chain.
	ctor := vm.NewNative("Ctor", 0, func(_ *VM, _ Value, _ []Value) (Value, error) { return UndefVal(), nil })
	vm.Define(ctor, vm.Names.Prototype, ObjVal(proto))
	isInst, err := vm.InstanceOf(ObjVal(obj), ObjVal(ctor))
	if err != nil || !isInst {
		t.Fatalf("InstanceOf = (%v, %v), want (true, nil)", isInst, err)
	}
	isInstPrim, err := vm.InstanceOf(NumVal(5), ObjVal(ctor))
	if err != nil || isInstPrim {
		t.Fatalf("InstanceOf primitive = (%v, %v), want (false, nil)", isInstPrim, err)
	}
	if _, err := vm.InstanceOf(ObjVal(obj), NumVal(1)); err == nil {
		t.Fatalf("expected error for non-callable instanceof RHS")
	}

	// KeyOf covers BigInt, Symbol, Bool, Null, Undef.
	bk, err := vm.KeyOf(vm.NewBigInt(big.NewInt(123)))
	if err != nil || vm.KeyText(bk) != "123" {
		t.Fatalf("KeyOf(BigInt) = (%v, %v)", bk, err)
	}
	sk, err := vm.KeyOf(SymVal(SymIterator))
	if err != nil || sk != SymIterator || vm.KeyText(sk) != "Symbol(Symbol.iterator)" {
		t.Fatalf("KeyOf(Sym) = (%v, %v)", sk, err)
	}
}
