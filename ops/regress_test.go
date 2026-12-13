package ops

import (
	"math/big"
	"testing"
)

func TestCmp16SurrogateTieBreak(t *testing.T) {
	// Lone high surrogate 0xD83D followed by 0xFFFF has UTF-16 units [0xD83D, 0xFFFF],
	// whereas U+1F600 has UTF-16 units [0xD83D, 0xDE00].
	loneThenHigh := EncodeUTF16Unit(0xD83D) + "\uFFFF"
	emoji := "\U0001F600"
	if got := Cmp16(loneThenHigh, emoji); got <= 0 {
		t.Fatalf("Cmp16(lone+FFFF, emoji) = %d, want > 0", got)
	}
	if got := Cmp16(emoji, loneThenHigh); got >= 0 {
		t.Fatalf("Cmp16(emoji, lone+FFFF) = %d, want < 0", got)
	}

	// Lone high surrogate alone is a proper UTF-16 prefix of U+1F600.
	loneOnly := EncodeUTF16Unit(0xD83D)
	if got := Cmp16(loneOnly, emoji); got >= 0 {
		t.Fatalf("Cmp16(loneOnly, emoji) = %d, want < 0", got)
	}
	if got := Cmp16(emoji, loneOnly); got <= 0 {
		t.Fatalf("Cmp16(emoji, loneOnly) = %d, want > 0", got)
	}

	// Equal and prefix cases.
	if got := Cmp16(emoji, emoji); got != 0 {
		t.Fatalf("Cmp16(emoji, emoji) = %d, want 0", got)
	}
	if got := Cmp16("ab", "abc"); got >= 0 {
		t.Fatalf("Cmp16(ab, abc) = %d, want < 0", got)
	}
	if got := Cmp16("abc", "ab"); got <= 0 {
		t.Fatalf("Cmp16(abc, ab) = %d, want > 0", got)
	}
}

func TestGetCallingShadowedByOwnData(t *testing.T) {
	// Own data property on child must shadow inherited getter on prototype.
	vm := NewVM()
	proto := vm.NewOrdinary()
	called := false
	getter := vm.NewNative("getX", 0, func(vm *VM, this Value, args []Value) (Value, error) {
		called = true
		return Value{}, vm.typeError("prototype getter should not run")
	})
	pair := vm.Heap.Alloc(&Obj{Kind: KindAccessorPair, GetFn: ObjVal(getter)})
	kX := vm.Atoms.Intern("x")
	vm.Heap.Get(proto).Props.Insert(kX, ObjVal(pair), PropEnumerable|PropAccessor)
	vm.Heap.Get(proto).Flags |= ObjAccessors

	child := vm.NewOrdinary()
	vm.Heap.Get(child).Proto = proto
	vm.Define(child, kX, NumVal(42))

	got, err := vm.getCalling(child, kX)
	if err != nil {
		t.Fatalf("getCalling unexpected error: %v", err)
	}
	if called {
		t.Fatal("inherited getter was invoked despite own data property shadowing it")
	}
	if got.Tag != TagNum || got.Num != 42 {
		t.Fatalf("getCalling = %v, want 42", got)
	}
}

func TestCopyPropsSymbolAccessorAndUnicodeString(t *testing.T) {
	// Verify symbol getter propagation and single-pass UTF-16 string copying in CopyProps.
	vm := NewVM()

	// Symbol getter error must propagate from CopyProps when ObjAccessors is set.
	srcErr := vm.NewOrdinary()
	throwGet := vm.NewNative("getSym", 0, func(vm *VM, this Value, args []Value) (Value, error) {
		return Value{}, vm.typeError("symbol getter boom")
	})
	errPair := vm.Heap.Alloc(&Obj{Kind: KindAccessorPair, GetFn: ObjVal(throwGet)})
	vm.Heap.Get(srcErr).Props.Insert(SymToStringTag, ObjVal(errPair), PropEnumerable|PropAccessor)
	vm.Heap.Get(srcErr).Flags |= ObjAccessors

	dstErr := vm.NewOrdinary()
	if err := vm.CopyProps(dstErr, ObjVal(srcErr), nil); err == nil {
		t.Fatal("CopyProps expected symbol getter error, got nil")
	}

	// Non-throwing enumerable symbol getter copies its computed value.
	srcOK := vm.NewOrdinary()
	okGet := vm.NewNative("getSymOK", 0, func(vm *VM, this Value, args []Value) (Value, error) {
		return vm.NewString("tagVal"), nil
	})
	okPair := vm.Heap.Alloc(&Obj{Kind: KindAccessorPair, GetFn: ObjVal(okGet)})
	vm.Heap.Get(srcOK).Props.Insert(SymToStringTag, ObjVal(okPair), PropEnumerable|PropAccessor)
	vm.Heap.Get(srcOK).Flags |= ObjAccessors

	dstOK := vm.NewOrdinary()
	if err := vm.CopyProps(dstOK, ObjVal(srcOK), nil); err != nil {
		t.Fatalf("CopyProps unexpected error: %v", err)
	}
	gotTag := vm.GetObj(dstOK, SymToStringTag)
	if gotTag.Tag != TagStr || vm.Atoms.Get(gotTag.Str) != "tagVal" {
		t.Fatalf("copied symbol prop = %v, want tagVal", gotTag)
	}

	// String CopyProps handles ASCII + emoji surrogate pair in a single pass and respects excluded.
	dstStr := vm.NewOrdinary()
	k1 := vm.Atoms.Intern("1")
	if err := vm.CopyProps(dstStr, vm.NewString("a\U0001F600z"), []Atom{k1}); err != nil {
		t.Fatalf("CopyProps(string) error: %v", err)
	}
	if vm.HasOwn(dstStr, k1) {
		t.Fatal("excluded index 1 was copied")
	}
	k0 := vm.Atoms.Intern("0")
	k2 := vm.Atoms.Intern("2")
	k3 := vm.Atoms.Intern("3")
	if v := vm.GetObj(dstStr, k0); v.Tag != TagStr || vm.Atoms.Get(v.Str) != "a" {
		t.Fatalf("index 0 = %v, want 'a'", v)
	}
	if v := vm.GetObj(dstStr, k2); v.Tag != TagStr || vm.Atoms.Get(v.Str) != EncodeUTF16Unit(0xDE00) {
		t.Fatalf("index 2 = %q, want low surrogate 0xDE00", vm.Atoms.Get(v.Str))
	}
	if v := vm.GetObj(dstStr, k3); v.Tag != TagStr || vm.Atoms.Get(v.Str) != "z" {
		t.Fatalf("index 3 = %v, want 'z'", v)
	}
}

func TestUnsparseRetainsNonIndexProps(t *testing.T) {
	// Transition an array to sparse mode, populate indexed + non-indexed props, then shrink to dense.
	vm := NewVM()
	arr := vm.NewArray([]Value{NumVal(1)})
	o := vm.Heap.Get(arr)
	kFoo := vm.Atoms.Intern("foo")
	kBar := vm.Atoms.Intern("bar")
	vm.Define(arr, kFoo, NumVal(100))
	vm.Define(arr, kBar, NumVal(200))

	// Trigger sparse storage at MaxArrayLen, then add > propIndexMin sparse indices.
	if err := vm.SetElem(ObjVal(arr), NumVal(float64(MaxArrayLen)), NumVal(999)); err != nil {
		t.Fatalf("SetElem(MaxArrayLen) error: %v", err)
	}
	for i := 50; i < 65; i++ {
		if err := vm.SetElem(ObjVal(arr), NumVal(float64(i)), NumVal(float64(i*2))); err != nil {
			t.Fatalf("SetElem(%d) error: %v", i, err)
		}
	}
	if o.Flags&ObjSparse == 0 {
		t.Fatal("expected array to become sparse")
	}

	// Setting length <= MaxArrayLen unsparses the array while retaining non-index properties.
	if err := vm.Set(ObjVal(arr), vm.Names.Length, NumVal(65)); err != nil {
		t.Fatalf("Set(length) error: %v", err)
	}
	if o.Flags&ObjSparse != 0 {
		t.Fatal("expected ObjSparse to be cleared")
	}
	if got := vm.ArrayLen(arr); got != 65 {
		t.Fatalf("ArrayLen = %d, want 65", got)
	}
	if v := vm.GetObj(arr, kFoo); v.Tag != TagNum || v.Num != 100 {
		t.Fatalf("foo = %v, want 100", v)
	}
	if v := vm.GetObj(arr, kBar); v.Tag != TagNum || v.Num != 200 {
		t.Fatalf("bar = %v, want 200", v)
	}
	v60, err := vm.GetElem(ObjVal(arr), NumVal(60))
	if err != nil || v60.Tag != TagNum || v60.Num != 120 {
		t.Fatalf("arr[60] = %v, err=%v, want 120", v60, err)
	}
}

func TestForInKeysPrototypeShadowing(t *testing.T) {
	vm := NewVM()
	proto := vm.NewOrdinary()
	kHidden := vm.Atoms.Intern("hidden")
	kKeep := vm.Atoms.Intern("keep")
	vm.Define(proto, kHidden, NumVal(1))
	vm.Define(proto, kKeep, NumVal(2))
	vm.Define(proto, vm.Names.Length, NumVal(99))

	arr := vm.NewArray([]Value{NumVal(10)})
	vm.Heap.Get(arr).Proto = proto
	vm.DefineHidden(arr, kHidden, NumVal(3))

	keys := vm.ForInKeys(ObjVal(arr))
	got := make([]string, len(keys))
	for i, kv := range keys {
		got[i] = vm.Atoms.Get(kv.Str)
	}
	if len(got) != 2 || got[0] != "0" || got[1] != "keep" {
		t.Fatalf("ForInKeys = %v, want [0 keep]", got)
	}
}

func TestBigIntStringParsingAndComparisons(t *testing.T) {
	vm := NewVM()

	// Exact StringToBigInt semantics in LooseEq.
	eqCases := []struct {
		big  string
		str  string
		want bool
	}{
		{"0", "", true},
		{"0", "  \t\n\uFEFF ", true},
		{"10", " 10 ", true},
		{"10", "010", true}, // leading zero is decimal, not octal
		{"8", "010", false},
		{"16", "0x10", true},
		{"8", "0o10", true},
		{"5", "0b101", true},
		{"42", "+42", true},
		{"-42", "-42", true},
		{"10", "1_0", false},
		{"16", "+0x10", false},
		{"0", "0x", false},
		{"0", "+", false},
		{"9007199254740993", "9007199254740993", true},
	}
	for _, tc := range eqCases {
		bi, _ := new(big.Int).SetString(tc.big, 10)
		got, err := vm.LooseEq(vm.NewBigInt(bi), vm.NewString(tc.str))
		if err != nil {
			t.Fatalf("LooseEq(%sn, %q) err: %v", tc.big, tc.str, err)
		}
		if got != tc.want {
			t.Fatalf("LooseEq(%sn, %q) = %v, want %v", tc.big, tc.str, got, tc.want)
		}
	}

	// Exact precision in LessThan between BigInt and String beyond 2^53.
	bHigh, _ := new(big.Int).SetString("9007199254740993", 10)
	lt, ok, err := vm.LessThan(vm.NewString("9007199254740992"), vm.NewBigInt(bHigh), true)
	if err != nil || !ok || !lt {
		t.Fatalf("9007199254740992 < 9007199254740993n = (%v, %v, %v), want (true, true, nil)", lt, ok, err)
	}
	lt, ok, err = vm.LessThan(vm.NewBigInt(bHigh), vm.NewString("9007199254740993"), true)
	if err != nil || !ok || lt {
		t.Fatalf("9007199254740993n < 9007199254740993 = (%v, %v, %v), want (false, true, nil)", lt, ok, err)
	}
	// Non-BigInt string returns valid=false (undefined in ECMAScript IsLessThan).
	_, ok, err = vm.LessThan(vm.NewBigInt(bHigh), vm.NewString("not-a-bigint"), true)
	if err != nil || ok {
		t.Fatalf("BigInt < not-a-bigint = (ok=%v, err=%v), want (false, nil)", ok, err)
	}
}

func TestIsIterableGetterNotInvokedTwice(t *testing.T) {
	vm := NewVM()
	obj := vm.NewOrdinary()
	calls := 0
	getter := vm.NewNative("getIter", 0, func(vm *VM, this Value, args []Value) (Value, error) {
		calls++
		return Value{}, vm.typeError("iterator getter threw")
	})
	pair := vm.Heap.Alloc(&Obj{Kind: KindAccessorPair, GetFn: ObjVal(getter)})
	vm.Heap.Get(obj).Props.Insert(SymIterator, ObjVal(pair), PropEnumerable|PropAccessor)
	vm.Heap.Get(obj).Flags |= ObjAccessors

	if !vm.IsIterable(ObjVal(obj)) {
		t.Fatal("IsIterable = false, want true for object with Symbol.iterator getter")
	}
	if calls != 0 {
		t.Fatalf("IsIterable invoked getter %d times, want 0", calls)
	}
	_, err := vm.GetIteratorIn(ObjVal(obj), IterForOf)
	if err == nil {
		t.Fatal("GetIteratorIn expected getter error, got nil")
	}
	if calls != 1 {
		t.Fatalf("GetIteratorIn invoked getter %d times, want 1", calls)
	}
}

// TestForInKeysFunctionAndExoticShadowing checks that function name/length and exotic own keys shadow prototype keys.
func TestForInKeysFunctionAndExoticShadowing(t *testing.T) {
	vm := NewVM()
	proto := vm.NewOrdinary()
	vm.Define(proto, vm.Names.Name, vm.NewString("protoName"))
	vm.Define(proto, vm.Names.Length, NumVal(99))
	kExtra := vm.Atoms.Intern("extra")
	vm.Define(proto, kExtra, NumVal(1))

	// A function's non-enumerable own name and length shadow enumerable prototype properties.
	fn := vm.NewNative("myFn", 2, nil)
	vm.Heap.Get(fn).Proto = proto
	keys := vm.ForInKeys(ObjVal(fn))
	if len(keys) != 1 || vm.Atoms.Get(keys[0].Str) != "extra" {
		t.Fatalf("ForInKeys(fn) = %v, want [extra]", keys)
	}

	// Deleting own name/length exposes the prototype's enumerable properties again.
	if _, err := vm.Delete(ObjVal(fn), vm.Names.Name); err != nil {
		t.Fatalf("Delete(fn.name) err: %v", err)
	}
	keys = vm.ForInKeys(ObjVal(fn))
	if len(keys) != 2 || vm.Atoms.Get(keys[0].Str) != "name" || vm.Atoms.Get(keys[1].Str) != "extra" {
		t.Fatalf("ForInKeys(fn after delete name) = %v, want [name, extra]", keys)
	}

	// Exotic non-enumerable own keys reported by ExoticHasOwn shadow deeper prototype keys.
	kHidden := vm.Atoms.Intern("exoticHidden")
	vm.Define(proto, kHidden, NumVal(7))
	ex := vm.Heap.Alloc(&Obj{Kind: KindExotic, Proto: proto})
	vm.Hooks.ExoticHasOwn = func(_ *VM, id ID, key Atom) bool {
		return id == ex && key == kHidden
	}
	exKeys := vm.ForInKeys(ObjVal(ex))
	for _, kv := range exKeys {
		if vm.Atoms.Get(kv.Str) == "exoticHidden" {
			t.Fatalf("ForInKeys(exotic) unexpectedly included shadowed key %q", "exoticHidden")
		}
	}
}


