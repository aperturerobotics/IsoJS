package ops

import (
	"math"
	"math/big"
	"strings"
	"testing"
)

func TestHintsGuardsAndBasicConversions(t *testing.T) {
	// Verify Hint names.
	if HintDefault.Name() != "default" || HintNumber.Name() != "number" || HintString.Name() != "string" {
		t.Fatalf("unexpected Hint names")
	}

	vm := NewVM()
	fn := ObjVal(vm.NewNative("f", 0, func(_ *VM, _ Value, _ []Value) (Value, error) { return UndefVal(), nil }))
	prom := ObjVal(vm.NewPromise())
	obj := ObjVal(vm.NewOrdinary())

	// Data guards reject opaque values and allow ordinary data objects.
	if !vm.IsOpaqueOperand(fn) || !vm.IsOpaqueOperand(prom) || vm.IsOpaqueOperand(obj) || vm.IsOpaqueOperand(NumVal(1)) {
		t.Fatalf("IsOpaqueOperand mismatch")
	}
	if err := vm.DataOperand(fn, "bad op"); err == nil || !strings.Contains(err.Error(), "bad op") {
		t.Fatalf("expected DataOperand error, got %v", err)
	}
	if err := vm.DataOperands(NumVal(1), prom); err == nil {
		t.Fatalf("expected DataOperands error for promise")
	}
	if err := vm.LooseEqOperands(fn, prom); err != nil {
		t.Fatalf("LooseEqOperands should allow object-to-object: %v", err)
	}
	if err := vm.LooseEqOperands(fn, NullVal()); err != nil {
		t.Fatalf("LooseEqOperands should allow nullish comparison: %v", err)
	}
	if err := vm.LooseEqOperands(fn, NumVal(1)); err == nil {
		t.Fatalf("LooseEqOperands should reject opaque vs primitive")
	}

	// Truthy, IsCallable, TypeOf, DescribeData.
	if vm.Truthy(BoolVal(false)) || vm.Truthy(NumVal(0)) || vm.Truthy(NumVal(math.NaN())) ||
		vm.Truthy(vm.NewString("")) || vm.Truthy(NullVal()) || vm.Truthy(UndefVal()) ||
		vm.Truthy(vm.NewBigInt(big.NewInt(0))) {
		t.Fatalf("expected falsy values to be false")
	}
	if !vm.Truthy(BoolVal(true)) || !vm.Truthy(NumVal(1)) || !vm.Truthy(vm.NewString("x")) ||
		!vm.Truthy(obj) || !vm.Truthy(SymVal(SymIterator)) || !vm.Truthy(vm.NewBigInt(big.NewInt(5))) {
		t.Fatalf("expected truthy values to be true")
	}
	if !vm.IsCallable(fn) || vm.IsCallable(obj) || vm.IsCallable(NumVal(1)) {
		t.Fatalf("IsCallable mismatch")
	}
	if vm.TypeOf(UndefVal()) != "undefined" || vm.TypeOf(NullVal()) != "object" ||
		vm.TypeOf(BoolVal(true)) != "boolean" || vm.TypeOf(NumVal(1)) != "number" ||
		vm.TypeOf(vm.NewString("a")) != "string" || vm.TypeOf(SymVal(SymIterator)) != "symbol" ||
		vm.TypeOf(vm.NewBigInt(big.NewInt(1))) != "bigint" || vm.TypeOf(fn) != "function" ||
		vm.TypeOf(obj) != "object" {
		t.Fatalf("TypeOf mismatch")
	}
	if vm.DescribeData(NullVal()) != "null" || vm.DescribeData(fn) != "a function" || vm.DescribeData(obj) != "a data object" {
		t.Fatalf("DescribeData mismatch")
	}
}

func TestNumberStringPrimitiveAndMapKeys(t *testing.T) {
	// Exercise NumberOf, StringOf, PrimitiveOf, OpPrimitive, and ErrorText.
	vm := NewVM()

	if n, err := vm.NumberOf(vm.NewString(" 42 ")); err != nil || n != 42 {
		t.Fatalf("NumberOf(' 42 ') = (%v, %v)", n, err)
	}
	if n, err := vm.NumberOf(BoolVal(true)); err != nil || n != 1 {
		t.Fatalf("NumberOf(true) = (%v, %v)", n, err)
	}
	if n, err := vm.NumberOf(NullVal()); err != nil || n != 0 {
		t.Fatalf("NumberOf(null) = (%v, %v)", n, err)
	}
	if n, err := vm.NumberOf(UndefVal()); err != nil || !math.IsNaN(n) {
		t.Fatalf("NumberOf(undef) = (%v, %v)", n, err)
	}
	if _, err := vm.NumberOf(SymVal(SymIterator)); err == nil {
		t.Fatalf("expected TypeError for NumberOf(symbol)")
	}
	if _, err := vm.NumberOf(vm.NewBigInt(big.NewInt(1))); err == nil {
		t.Fatalf("expected TypeError for NumberOf(bigint)")
	}

	// Custom Symbol.toPrimitive takes precedence over valueOf/toString.
	custom := vm.NewOrdinary()
	toPrim := vm.NewNative("toPrimitive", 1, func(vm *VM, _ Value, args []Value) (Value, error) {
		if vm.Atoms.Get(args[0].Str) == "number" {
			return NumVal(123), nil
		}
		return vm.NewString("custom-str"), nil
	})
	vm.Define(custom, SymToPrimitive, ObjVal(toPrim))

	pNum, err := vm.PrimitiveOf(ObjVal(custom), HintNumber)
	if err != nil || pNum.Num != 123 {
		t.Fatalf("PrimitiveOf(number) = (%v, %v)", pNum, err)
	}
	sid, err := vm.StringOf(ObjVal(custom))
	if err != nil || vm.Atoms.Get(sid) != "custom-str" {
		t.Fatalf("StringOf(custom) = (%q, %v)", vm.Atoms.Get(sid), err)
	}

	// OpPrimitive charges fuel when partner is an object.
	beforeFuel := vm.FuelUsed
	if _, err := vm.OpPrimitive(NumVal(5), ObjVal(custom), HintDefault); err != nil {
		t.Fatalf("OpPrimitive failed: %v", err)
	}
	if vm.FuelUsed != beforeFuel+1 {
		t.Fatalf("expected OpPrimitive to charge 1 fuel, delta=%d", vm.FuelUsed-beforeFuel)
	}

	// MapKey / LookupMapKey / MapEntryKey / StaticID.
	unseen := vm.NewString("never-interned-key")
	if _, ok := vm.LookupMapKey(unseen); ok {
		t.Fatalf("LookupMapKey should return false for unseen string")
	}
	mk := vm.MapKey(unseen)
	if mk.Kind != MapKeyStr {
		t.Fatalf("MapKey(string) kind = %v, want MapKeyStr", mk.Kind)
	}
	if mk2, ok := vm.LookupMapKey(unseen); !ok || mk2 != mk {
		t.Fatalf("LookupMapKey after MapKey = (%+v, %v)", mk2, ok)
	}
	entryKey := vm.MapEntryKey(mk, unseen)
	if entryKey.Tag != TagStr || vm.Atoms.Get(entryKey.Str) != "never-interned-key" {
		t.Fatalf("MapEntryKey mismatch: %+v", entryKey)
	}

	// -0 and +0 normalize to the same MapKey; NaNs normalize to the same MapKey.
	negZero := math.Copysign(0, -1)
	if vm.MapKey(NumVal(negZero)) != vm.MapKey(NumVal(0)) {
		t.Fatalf("-0 and +0 should share MapKey")
	}
	otherNaN := math.Float64frombits(0x7ff8000000000001)
	if vm.MapKey(NumVal(math.NaN())) != vm.MapKey(NumVal(otherNaN)) {
		t.Fatalf("NaN values should share MapKey")
	}
	if vm.Atoms.Get(vm.StaticID("hello")) != "hello" {
		t.Fatalf("StaticID mismatch")
	}

	// ErrorText extracts message from Error object.
	te := vm.typeError("boom")
	if vm.ErrorText(te.Val) != "boom" {
		t.Fatalf("ErrorText = %q, want 'boom'", vm.ErrorText(te.Val))
	}
}

func TestAddArithLessThanAndLooseEq(t *testing.T) {
	// Exercise Add, Arith, LessThan, and LooseEq across numbers, strings, BigInts, and objects.
	vm := NewVM()

	sum, err := vm.Add(NumVal(2), NumVal(3))
	if err != nil || sum.Num != 5 {
		t.Fatalf("2 + 3 = (%v, %v)", sum, err)
	}
	cat, err := vm.Add(vm.NewString("x"), NumVal(7))
	if err != nil || vm.Atoms.Get(cat.Str) != "x7" {
		t.Fatalf("'x' + 7 = (%v, %v)", cat, err)
	}
	cat2, err := vm.Add(NumVal(7), vm.NewString("x"))
	if err != nil || vm.Atoms.Get(cat2.Str) != "7x" {
		t.Fatalf("7 + 'x' = (%v, %v)", cat2, err)
	}

	// BigInt arithmetic and mixed-type rejection.
	b10 := vm.NewBigInt(big.NewInt(10))
	b3 := vm.NewBigInt(big.NewInt(3))
	bSum, err := vm.Add(b10, b3)
	if err != nil || vm.Heap.BigInts[bSum.ID].Int64() != 13 {
		t.Fatalf("10n + 3n = (%v, %v)", bSum, err)
	}
	if _, err := vm.Add(b10, NumVal(3)); err == nil {
		t.Fatalf("expected TypeError mixing BigInt and Number")
	}
	bRem, err := vm.Arith(ArithMod, b10, b3)
	if err != nil || vm.Heap.BigInts[bRem.ID].Int64() != 1 {
		t.Fatalf("10n %% 3n = (%v, %v)", bRem, err)
	}

	// Arith operators: Sub, Mul, Div, Mod, Lt, Gt, Le, Ge, StrictEq, StrictNe.
	if v, err := vm.Arith(ArithSub, NumVal(9), NumVal(4)); err != nil || v.Num != 5 {
		t.Fatalf("9 - 4 = (%v, %v)", v, err)
	}
	if v, err := vm.Arith(ArithMul, NumVal(3), NumVal(4)); err != nil || v.Num != 12 {
		t.Fatalf("3 * 4 = (%v, %v)", v, err)
	}
	if v, err := vm.Arith(ArithDiv, NumVal(10), NumVal(4)); err != nil || v.Num != 2.5 {
		t.Fatalf("10 / 4 = (%v, %v)", v, err)
	}
	if v, err := vm.Arith(ArithMod, NumVal(10), NumVal(3)); err != nil || v.Num != 1 {
		t.Fatalf("10 %% 3 = (%v, %v)", v, err)
	}
	if v, err := vm.Arith(ArithLt, NumVal(2), NumVal(3)); err != nil || !v.Bool {
		t.Fatalf("2 < 3 failed")
	}
	if v, err := vm.Arith(ArithGt, NumVal(5), NumVal(3)); err != nil || !v.Bool {
		t.Fatalf("5 > 3 failed")
	}
	if v, err := vm.Arith(ArithLe, NumVal(3), NumVal(3)); err != nil || !v.Bool {
		t.Fatalf("3 <= 3 failed")
	}
	if v, err := vm.Arith(ArithGe, NumVal(3), NumVal(3)); err != nil || !v.Bool {
		t.Fatalf("3 >= 3 failed")
	}
	if v, err := vm.Arith(ArithStrictEq, NumVal(3), NumVal(3)); err != nil || !v.Bool {
		t.Fatalf("3 === 3 failed")
	}
	if v, err := vm.Arith(ArithStrictNe, NumVal(3), vm.NewString("3")); err != nil || !v.Bool {
		t.Fatalf("3 !== '3' failed")
	}

	// LessThan returns valid=false for NaN.
	if _, valid, err := vm.LessThan(NumVal(math.NaN()), NumVal(1), true); err != nil || valid {
		t.Fatalf("LessThan(NaN, 1) should return valid=false")
	}
	if lt, valid, err := vm.LessThan(vm.NewString("a"), vm.NewString("b"), true); err != nil || !valid || !lt {
		t.Fatalf("LessThan('a', 'b') = (%v, %v, %v)", lt, valid, err)
	}

	// LooseEq checks null==undefined, number==string, bool coercion, and BigInt==number.
	if eq, err := vm.LooseEq(NullVal(), UndefVal()); err != nil || !eq {
		t.Fatalf("null == undefined should be true")
	}
	if eq, err := vm.LooseEq(NumVal(42), vm.NewString("42")); err != nil || !eq {
		t.Fatalf("42 == '42' should be true")
	}
	if eq, err := vm.LooseEq(BoolVal(true), NumVal(1)); err != nil || !eq {
		t.Fatalf("true == 1 should be true")
	}
	if eq, err := vm.LooseEq(b10, NumVal(10)); err != nil || !eq {
		t.Fatalf("10n == 10 should be true")
	}
	if eq, err := vm.LooseEq(b10, NumVal(10.5)); err != nil || eq {
		t.Fatalf("10n == 10.5 should be false")
	}
}
