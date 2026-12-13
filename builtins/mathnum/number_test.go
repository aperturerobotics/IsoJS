package builtins

import (
	"math"
	"math/big"
	"testing"
)

func TestNumberConstructorAndConstants(t *testing.T) {
	// Verify Number constants, constructor conversions, BigInt conversion, and new rejection.
	vm := newTestVM(t)
	numObj := vm.Globals["Number"].Obj
	ctor := vm.Heap[numObj].Fn

	if mustNum(t, vm.Heap[numObj].Props["MAX_SAFE_INTEGER"]) != MaxSafeInteger {
		t.Fatalf("unexpected MAX_SAFE_INTEGER")
	}
	if mustNum(t, vm.Heap[numObj].Props["MIN_SAFE_INTEGER"]) != MinSafeInteger {
		t.Fatalf("unexpected MIN_SAFE_INTEGER")
	}
	if !math.IsNaN(mustNum(t, vm.Heap[numObj].Props["NaN"])) {
		t.Fatalf("expected Number.NaN to be NaN")
	}
	if !math.IsInf(mustNum(t, vm.Heap[numObj].Props["POSITIVE_INFINITY"]), 1) {
		t.Fatalf("expected +Inf")
	}
	if !math.IsInf(mustNum(t, vm.Heap[numObj].Props["NEGATIVE_INFINITY"]), -1) {
		t.Fatalf("expected -Inf")
	}

	// new Number(...) throws TypeError.
	_, err := ctor(vm, UninitValue(), nil, numObj)
	assertJSError(t, err, "TypeError", "new Number(...) is not supported")

	// Number() -> 0, Number(" 42 ") -> 42, Number(BigInt(9007199254740991)) -> 9007199254740991.
	res, err := ctor(vm, UndefValue(), nil, numObj)
	if err != nil || mustNum(t, res) != 0 {
		t.Fatalf("Number() = %v, %v", res, err)
	}
	res, err = ctor(vm, UndefValue(), []Value{vm.StringVal(" 42 ")}, numObj)
	if err != nil || mustNum(t, res) != 42 {
		t.Fatalf("Number(' 42 ') = %v, %v", res, err)
	}
	res, err = ctor(vm, UndefValue(), []Value{BigValue(big.NewInt(9007199254740991))}, numObj)
	if err != nil || mustNum(t, res) != MaxSafeInteger {
		t.Fatalf("Number(BigInt) = %v, %v", res, err)
	}
}

func TestNumberStaticPredicatesAndParsers(t *testing.T) {
	// Test isInteger, isSafeInteger, isFinite, isNaN, parseInt, and parseFloat.
	vm := newTestVM(t)
	numObj := vm.Globals["Number"].Obj

	checkBool := func(method string, arg Value, want bool) {
		t.Helper()
		res, err := vm.CallMethod(numObj, method, UndefValue(), arg)
		if err != nil || mustBool(t, res) != want {
			t.Fatalf("Number.%s(%v) = %v, %v; want %v", method, arg, res, err, want)
		}
	}

	checkBool("isInteger", NumValue(5), true)
	checkBool("isInteger", NumValue(5.5), false)
	checkBool("isInteger", NumValue(math.Inf(1)), false)
	checkBool("isInteger", vm.StringVal("5"), false)

	checkBool("isSafeInteger", NumValue(MaxSafeInteger), true)
	checkBool("isSafeInteger", NumValue(MaxSafeInteger+1), false)
	checkBool("isSafeInteger", NumValue(1.5), false)

	checkBool("isFinite", NumValue(123), true)
	checkBool("isFinite", NumValue(math.Inf(-1)), false)
	checkBool("isFinite", vm.StringVal("123"), false)

	checkBool("isNaN", NumValue(math.NaN()), true)
	checkBool("isNaN", NumValue(0), false)
	checkBool("isNaN", vm.StringVal("NaN"), false)

	// parseInt & parseFloat.
	res, err := vm.CallMethod(numObj, "parseInt", UndefValue(), vm.StringVal("  0x1f"))
	if err != nil || mustNum(t, res) != 31 {
		t.Fatalf("parseInt('0x1f') = %v, %v", res, err)
	}
	res, err = vm.CallMethod(numObj, "parseInt", UndefValue(), vm.StringVal("-101"), NumValue(2))
	if err != nil || mustNum(t, res) != -5 {
		t.Fatalf("parseInt('-101', 2) = %v, %v", res, err)
	}
	res, err = vm.CallMethod(numObj, "parseFloat", UndefValue(), vm.StringVal("  -3.14e1xyz"))
	if err != nil || mustNum(t, res) != -31.4 {
		t.Fatalf("parseFloat = %v, %v", res, err)
	}
}

func TestNumberPrototypeFormatting(t *testing.T) {
	// Test toFixed, toString(radix), toExponential, toPrecision, valueOf, toLocaleString, and errors.
	vm := newTestVM(t)
	np := vm.Realm.NumberProto

	// Non-Number receiver throws TypeError.
	_, err := vm.CallMethod(np, "toFixed", vm.StringVal("1"))
	assertJSError(t, err, "TypeError", "Number.prototype.toFixed requires that 'this' be a Number.")

	// toFixed preserves sign on rounding to zero and validates range.
	res, err := vm.CallMethod(np, "toFixed", NumValue(-0.0001), NumValue(2))
	if err != nil || mustStr(t, vm, res) != "-0.00" {
		t.Fatalf("(-0.0001).toFixed(2) = %q, %v", mustStr(t, vm, res), err)
	}
	res, err = vm.CallMethod(np, "toFixed", NumValue(1e21), NumValue(2))
	if err != nil || mustStr(t, vm, res) != "1e+21" {
		t.Fatalf("(1e21).toFixed(2) = %q, %v", mustStr(t, vm, res), err)
	}
	_, err = vm.CallMethod(np, "toFixed", NumValue(1), NumValue(101))
	assertJSError(t, err, "RangeError", "toFixed() argument must be between 0 and 100")

	// toString with default radix 10 and base 16 / base 2 / invalid radix.
	res, err = vm.CallMethod(np, "toString", NumValue(255), NumValue(16))
	if err != nil || mustStr(t, vm, res) != "ff" {
		t.Fatalf("(255).toString(16) = %q, %v", mustStr(t, vm, res), err)
	}
	res, err = vm.CallMethod(np, "toString", NumValue(-5.5), NumValue(2))
	if err != nil || mustStr(t, vm, res) != "-101.1" {
		t.Fatalf("(-5.5).toString(2) = %q, %v", mustStr(t, vm, res), err)
	}
	_, err = vm.CallMethod(np, "toString", NumValue(10), NumValue(37))
	assertJSError(t, err, "RangeError", "toString() radix argument must be between 2 and 36")

	// toExponential and toPrecision.
	res, err = vm.CallMethod(np, "toExponential", NumValue(1234.5), NumValue(2))
	if err != nil || mustStr(t, vm, res) != "1.23e+3" {
		t.Fatalf("toExponential = %q, %v", mustStr(t, vm, res), err)
	}
	_, err = vm.CallMethod(np, "toExponential", NumValue(1), NumValue(-1))
	assertJSError(t, err, "RangeError", "toExponential() argument must be between 0 and 100")

	res, err = vm.CallMethod(np, "toPrecision", NumValue(123.456), NumValue(4))
	if err != nil || mustStr(t, vm, res) != "123.5" {
		t.Fatalf("toPrecision(4) = %q, %v", mustStr(t, vm, res), err)
	}
	res, err = vm.CallMethod(np, "toPrecision", NumValue(0), NumValue(3))
	if err != nil || mustStr(t, vm, res) != "0.00" {
		t.Fatalf("(0).toPrecision(3) = %q, %v", mustStr(t, vm, res), err)
	}
	_, err = vm.CallMethod(np, "toPrecision", NumValue(1), NumValue(0))
	assertJSError(t, err, "RangeError", "toPrecision() argument must be between 1 and 100")

	// valueOf and toLocaleString (with and without LocaleProvider).
	res, err = vm.CallMethod(np, "valueOf", NumValue(7.5))
	if err != nil || mustNum(t, res) != 7.5 {
		t.Fatalf("valueOf = %v, %v", res, err)
	}
	res, err = vm.CallMethod(np, "toLocaleString", NumValue(42))
	if err != nil || mustStr(t, vm, res) != "42" {
		t.Fatalf("toLocaleString default = %q, %v", mustStr(t, vm, res), err)
	}
	vm.Locale = &mockLocale{}
	res, err = vm.CallMethod(np, "toLocaleString", NumValue(42))
	if err != nil || mustStr(t, vm, res) != "LOC:42" {
		t.Fatalf("toLocaleString host = %q, %v", mustStr(t, vm, res), err)
	}
}
