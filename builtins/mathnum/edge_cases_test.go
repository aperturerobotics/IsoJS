package builtins

import (
	"math"
	"testing"
)

func TestStringUTF16CallbackAndErrorEdgeCases(t *testing.T) {
	// Cover UTF-16 replace16 templates/callbacks, lone-surrogate split, unsupported callback, and object iterator.
	vm := newTestVM(t)
	sp := vm.Realm.StringProto

	// replace16 template tokens $$, $&, $backtick, $' on non-ASCII subject.
	res, err := vm.CallMethod(sp, "replace", vm.StringVal("😀b😀"), vm.StringVal("b"), vm.StringVal("[$$|$&|$\x60|$']"))
	if err != nil || mustStr(t, vm, res) != "😀[$|b|😀|😀]😀" {
		t.Fatalf("replace16 template = %q, %v", mustStr(t, vm, res), err)
	}

	// replace16 with callback returning an object converted via ToPrim.
	cb := vm.NewCallback(func(vm *VM, args []Value) (Value, error) {
		o := vm.NewObject()
		vm.Heap[o].ToPrim = func(vm *VM, _ Hint) (Value, error) {
			return vm.StringVal("OK"), nil
		}
		return ObjValue(o), nil
	})
	res, err = vm.CallMethod(sp, "replaceAll", vm.StringVal("😀x😀"), vm.StringVal("😀"), cb)
	if err != nil || mustStr(t, vm, res) != "OKxOK" {
		t.Fatalf("replace16 callback = %q, %v", mustStr(t, vm, res), err)
	}

	// Unsupported function callback throws TypeError.
	badFn := vm.NewCallback(nil)
	vm.Heap[badFn.Obj].UnsupportedFn = true
	_, err = vm.CallMethod(sp, "replace", vm.StringVal("abc"), vm.StringVal("a"), badFn)
	assertJSError(t, err, "TypeError", "callback is not supported")

	// Lone-surrogate split and undefined separator with limit 0.
	lone := StrValue(vm.Atoms.AllocUnits([]uint16{'a', 0xD800, 'b'}))
	sep := StrValue(vm.Atoms.AllocUnits([]uint16{0xD800}))
	res, err = vm.CallMethod(sp, "split", lone, sep)
	if err != nil || len(vm.Heap[res.Obj].Items) != 2 {
		t.Fatalf("lone split = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "split", vm.StringVal("abc"), UndefValue(), NumValue(0))
	if err != nil || len(vm.Heap[res.Obj].Items) != 0 {
		t.Fatalf("split(undef, 0) = %v, %v", res, err)
	}

	// RegExp replace with callback and capturing groups, plus non-global match and capturing split.
	reCap, _ := vm.NewRegExp("(a)(b)", "g")
	capCB := vm.NewCallback(func(vm *VM, args []Value) (Value, error) {
		return vm.StringVal(vm.Text(args[2].Str) + vm.Text(args[1].Str)), nil
	})
	res, err = vm.CallMethod(sp, "replace", vm.StringVal("xabyabz"), reCap, capCB)
	if err != nil || mustStr(t, vm, res) != "xbaybaz" {
		t.Fatalf("RegExp replace callback = %q, %v", mustStr(t, vm, res), err)
	}

	reSingle, _ := vm.NewRegExp("(a)(b)", "")
	res, err = vm.CallMethod(sp, "match", vm.StringVal("zab"), reSingle)
	if err != nil || len(vm.Heap[res.Obj].Items) != 3 {
		t.Fatalf("non-global match = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "split", vm.StringVal("xaby"), reSingle)
	if err != nil || len(vm.Heap[res.Obj].Items) != 4 {
		t.Fatalf("capturing split = %v, %v", res, err)
	}

	// [Symbol.iterator] on an object receiver uses BuiltinString ("[object Object]").
	iterFn := vm.Heap[sp].Hidden[SymIterator]
	objVal := ObjValue(vm.NewObject())
	iterVal, err := vm.Heap[iterFn.Obj].Fn(vm, objVal, nil, iterFn.Obj)
	if err != nil || len(vm.Heap[iterVal.Obj].IterItems) != len("[object Object]") {
		t.Fatalf("object iterator = %v, %v", iterVal, err)
	}
}

func TestLocaleCollationHangulAndMathEdgeCases(t *testing.T) {
	// Cover locale list array, collation option validation, Hangul NFC/NFD, F16Round, SumPrecise, and Math object args.
	vm := newTestVM(t)
	sp := vm.Realm.StringProto
	m := vm.Realm.MathObj

	// Locale list array + valid and invalid collation option.
	ml := &mockLocale{}
	vm.Locale = ml
	locales := vm.NewArray([]Value{vm.StringVal("en-419-x-priv"), vm.StringVal("de-DE")})
	optID := vm.NewObject()
	vm.Heap[optID].Props["collation"] = vm.StringVal("phonebk")
	res, err := vm.CallMethod(sp, "localeCompare", vm.StringVal("a"), vm.StringVal("b"), locales, ObjValue(optID))
	if err != nil || mustNum(t, res) != -1 {
		t.Fatalf("localeCompare list = %v, %v", res, err)
	}
	if ml.gotOpts == nil || ml.gotOpts.Collation == nil || *ml.gotOpts.Collation != "phonebk" {
		t.Fatalf("expected collation phonebk, got %+v", ml.gotOpts)
	}

	badColl := vm.NewObject()
	vm.Heap[badColl].Props["collation"] = vm.StringVal("x")
	_, err = vm.CallMethod(sp, "localeCompare", vm.StringVal("a"), vm.StringVal("b"), UndefValue(), ObjValue(badColl))
	assertJSError(t, err, "RangeError", "well-formed collation value")

	// Hangul syllable NFD/NFC round-trip and Cmp16.
	nfd, ok := NormalizeUnicode("\uAC01", "NFD")
	if !ok || nfd != "\u1100\u1161\u11A8" {
		t.Fatalf("Hangul NFD = %q, %v", nfd, ok)
	}
	nfc, ok := NormalizeUnicode(nfd, "NFC")
	if !ok || nfc != "\uAC01" {
		t.Fatalf("Hangul NFC = %q, %v", nfc, ok)
	}
	if vm.Atoms.SRef(vm.Atoms.Alloc("😀")).Cmp16(vm.Atoms.SRef(vm.Atoms.Alloc("a"))) <= 0 {
		t.Fatalf("expected emoji > 'a' in Cmp16")
	}

	// Math.round via CallMethod, object ToPrimitive in unaryMath/binaryMath.
	res, err = vm.CallMethod(m, "round", UndefValue(), NumValue(2.5))
	if err != nil || mustNum(t, res) != 3 {
		t.Fatalf("Math.round(2.5) = %v, %v", res, err)
	}
	numObj := vm.NewObject()
	vm.Heap[numObj].ToPrim = func(vm *VM, _ Hint) (Value, error) {
		return NumValue(9), nil
	}
	res, err = vm.CallMethod(m, "sqrt", UndefValue(), ObjValue(numObj))
	if err != nil || mustNum(t, res) != 3 {
		t.Fatalf("Math.sqrt(obj) = %v, %v", res, err)
	}
	res, err = vm.CallMethod(m, "pow", UndefValue(), ObjValue(numObj), NumValue(2))
	if err != nil || mustNum(t, res) != 81 {
		t.Fatalf("Math.pow(obj, 2) = %v, %v", res, err)
	}

	// F16Round subnormal, negative overflow, negative underflow, NaN, and -0.0.
	if F16Round(5.960464477539063e-8) != 5.960464477539063e-8 {
		t.Fatalf("F16Round smallest subnormal failed")
	}
	if !math.IsInf(F16Round(-70000), -1) {
		t.Fatalf("F16Round(-70000) should be -Inf")
	}
	if !math.Signbit(F16Round(-1e-10)) || F16Round(-1e-10) != 0 {
		t.Fatalf("F16Round(-1e-10) should be -0.0")
	}
	if !math.IsNaN(F16Round(math.NaN())) {
		t.Fatalf("F16Round(NaN) should be NaN")
	}

	// SumPrecise special values: +Inf, -Inf, +Inf + -Inf = NaN, NaN, [-0.0, +0.0].
	if !math.IsInf(SumPrecise([]float64{1, math.Inf(1)}), 1) {
		t.Fatalf("SumPrecise(+Inf) failed")
	}
	if !math.IsInf(SumPrecise([]float64{1, math.Inf(-1)}), -1) {
		t.Fatalf("SumPrecise(-Inf) failed")
	}
	if !math.IsNaN(SumPrecise([]float64{math.Inf(1), math.Inf(-1)})) {
		t.Fatalf("SumPrecise(+Inf, -Inf) should be NaN")
	}
	if !math.IsNaN(SumPrecise([]float64{math.NaN(), 1})) {
		t.Fatalf("SumPrecise(NaN) should be NaN")
	}
	negZero := math.Copysign(0, -1)
	if math.Signbit(SumPrecise([]float64{negZero, 0})) {
		t.Fatalf("SumPrecise(-0, +0) should be +0")
	}
	if s := SumPrecise([]float64{1e30, 1e10, 1, -1e30, -1e10}); s != 1 {
		t.Fatalf("SumPrecise multi-partial = %v, want 1", s)
	}
}
