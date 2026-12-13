package builtins

import (
	"errors"
	"math"
	"testing"
)

func TestMathConstantsAndUnaryFunctions(t *testing.T) {
	// Verify Math constants and representative unary Math functions.
	vm := newTestVM(t)
	m := vm.Realm.MathObj

	if mustNum(t, vm.Heap[m].Props["PI"]) != math.Pi {
		t.Fatalf("unexpected Math.PI")
	}
	if mustNum(t, vm.Heap[m].Props["E"]) != math.E {
		t.Fatalf("unexpected Math.E")
	}
	if mustNum(t, vm.Heap[m].Props["SQRT2"]) != math.Sqrt2 {
		t.Fatalf("unexpected Math.SQRT2")
	}

	// Test unary methods including sign, clz32, fround, f16round, and trig/log/exp.
	cases := []struct {
		name string
		arg  float64
		want float64
	}{
		{"abs", -42, 42},
		{"floor", 3.9, 3},
		{"ceil", 3.1, 4},
		{"trunc", -3.9, -3},
		{"sqrt", 16, 4},
		{"cbrt", 27, 3},
		{"sign", -5, -1},
		{"sign", 5, 1},
		{"clz32", 1, 31},
		{"clz32", 0, 32},
		{"fround", 1.337, float64(float32(1.337))},
		{"f16round", 1.337, 1.3369140625},
		{"f16round", 65536, math.Inf(1)},
		{"f16round", 1e-10, 0},
		{"exp", 0, 1},
		{"expm1", 0, 0},
		{"log", 1, 0},
		{"log2", 8, 3},
		{"log10", 1000, 3},
		{"log1p", 0, 0},
		{"sin", 0, 0},
		{"cos", 0, 1},
		{"tan", 0, 0},
		{"asin", 0, 0},
		{"acos", 1, 0},
		{"atan", 0, 0},
		{"sinh", 0, 0},
		{"cosh", 0, 1},
		{"tanh", 0, 0},
		{"asinh", 0, 0},
		{"acosh", 1, 0},
		{"atanh", 0, 0},
	}
	for _, tc := range cases {
		res, err := vm.CallMethod(m, tc.name, UndefValue(), NumValue(tc.arg))
		if err != nil {
			t.Fatalf("Math.%s(%v) err = %v", tc.name, tc.arg, err)
		}
		got := mustNum(t, res)
		if got != tc.want {
			t.Fatalf("Math.%s(%v) = %v, want %v", tc.name, tc.arg, got, tc.want)
		}
	}

	// Math.sign(-0.0) preserves -0.0; Math.sign(NaN) is NaN.
	negZero := math.Copysign(0, -1)
	res, err := vm.CallMethod(m, "sign", UndefValue(), NumValue(negZero))
	if err != nil || !math.Signbit(mustNum(t, res)) || mustNum(t, res) != 0 {
		t.Fatalf("Math.sign(-0) = %v, %v", res, err)
	}
	res, err = vm.CallMethod(m, "sign", UndefValue(), NumValue(math.NaN()))
	if err != nil || !math.IsNaN(mustNum(t, res)) {
		t.Fatalf("Math.sign(NaN) = %v, %v", res, err)
	}
}

func TestMathRoundMinMaxImulPowAtan2(t *testing.T) {
	// Test ECMA-262 edge cases for round, min, max, imul, pow, and atan2.
	vm := newTestVM(t)
	m := vm.Realm.MathObj
	negZero := math.Copysign(0, -1)

	// Math.round ties toward +Infinity and preserves -0.0 for [-0.5, -0.0].
	if MathRound(0.5) != 1 || MathRound(-0.5) != 0 || !math.Signbit(MathRound(-0.5)) {
		t.Fatalf("MathRound tie edge cases failed")
	}
	if MathRound(0.49999999999999994) != 0 {
		t.Fatalf("MathRound(0.5 - 1ulp) should be 0")
	}
	if !math.IsNaN(MathRound(math.NaN())) || !math.IsInf(MathRound(math.Inf(1)), 1) {
		t.Fatalf("MathRound non-finite failed")
	}

	// MathMin2 / MathMax2 signed-zero and NaN semantics.
	if !math.Signbit(MathMin2(0, negZero)) || math.Signbit(MathMax2(negZero, 0)) {
		t.Fatalf("signed zero tie-break failed")
	}
	if !math.IsNaN(MathMin2(1, math.NaN())) || !math.IsNaN(MathMax2(math.NaN(), 1)) {
		t.Fatalf("NaN propagation failed")
	}

	// Variadic Math.max and Math.min.
	res, err := vm.CallMethod(m, "max", UndefValue())
	if err != nil || !math.IsInf(mustNum(t, res), -1) {
		t.Fatalf("Math.max() = %v, %v", res, err)
	}
	res, err = vm.CallMethod(m, "min", UndefValue())
	if err != nil || !math.IsInf(mustNum(t, res), 1) {
		t.Fatalf("Math.min() = %v, %v", res, err)
	}
	res, err = vm.CallMethod(m, "max", UndefValue(), NumValue(negZero), NumValue(0))
	if err != nil || math.Signbit(mustNum(t, res)) {
		t.Fatalf("Math.max(-0, +0) should be +0")
	}
	res, err = vm.CallMethod(m, "min", UndefValue(), NumValue(0), NumValue(negZero))
	if err != nil || !math.Signbit(mustNum(t, res)) {
		t.Fatalf("Math.min(+0, -0) should be -0")
	}

	// Math.imul, Math.pow, Math.atan2.
	res, err = vm.CallMethod(m, "imul", UndefValue(), NumValue(0xffffffff), NumValue(5))
	if err != nil || mustNum(t, res) != -5 {
		t.Fatalf("Math.imul(-1, 5) = %v, %v", res, err)
	}
	res, err = vm.CallMethod(m, "pow", UndefValue(), NumValue(1), NumValue(math.Inf(1)))
	if err != nil || !math.IsNaN(mustNum(t, res)) {
		t.Fatalf("Math.pow(1, Inf) = %v, %v", res, err)
	}
	res, err = vm.CallMethod(m, "pow", UndefValue(), NumValue(math.NaN()), NumValue(0))
	if err != nil || mustNum(t, res) != 1 {
		t.Fatalf("Math.pow(NaN, 0) = %v, %v", res, err)
	}
	res, err = vm.CallMethod(m, "atan2", UndefValue(), NumValue(0), NumValue(1))
	if err != nil || mustNum(t, res) != 0 {
		t.Fatalf("Math.atan2(0, 1) = %v, %v", res, err)
	}
}

func TestMathHypotAndSumPrecise(t *testing.T) {
	// Test Math.hypot (0, 1, 2, 3, 4+ args, Inf/NaN precedence) and Math.sumPrecise.
	vm := newTestVM(t)
	m := vm.Realm.MathObj

	// hypot edge cases.
	res, err := vm.CallMethod(m, "hypot", UndefValue())
	if err != nil || mustNum(t, res) != 0 {
		t.Fatalf("Math.hypot() = %v, %v", res, err)
	}
	res, err = vm.CallMethod(m, "hypot", UndefValue(), NumValue(-7))
	if err != nil || mustNum(t, res) != 7 {
		t.Fatalf("Math.hypot(-7) = %v, %v", res, err)
	}
	res, err = vm.CallMethod(m, "hypot", UndefValue(), NumValue(3), NumValue(4))
	if err != nil || mustNum(t, res) != 5 {
		t.Fatalf("Math.hypot(3, 4) = %v, %v", res, err)
	}
	res, err = vm.CallMethod(m, "hypot", UndefValue(), NumValue(2), NumValue(3), NumValue(6))
	if err != nil || mustNum(t, res) != 7 {
		t.Fatalf("Math.hypot(2, 3, 6) = %v, %v", res, err)
	}

	res, err = vm.CallMethod(m, "hypot", UndefValue(), NumValue(1), NumValue(2), NumValue(2), NumValue(4))
	if err != nil || math.Abs(mustNum(t, res)-5) > 1e-12 {
		t.Fatalf("Math.hypot(1, 2, 2, 4) = %v, %v", res, err)
	}
	res, err = vm.CallMethod(m, "hypot", UndefValue(), NumValue(math.Inf(-1)), NumValue(math.NaN()))
	if err != nil || !math.IsInf(mustNum(t, res), 1) {
		t.Fatalf("Math.hypot(-Inf, NaN) should be +Inf, got %v", res)
	}

	// Math.sumPrecise: exact cancellation of 1e20 + 1 - 1e20 == 1.
	arr := vm.NewArray([]Value{NumValue(1e20), NumValue(1), NumValue(-1e20)})
	res, err = vm.CallMethod(m, "sumPrecise", UndefValue(), arr)
	if err != nil || mustNum(t, res) != 1 {
		t.Fatalf("Math.sumPrecise([1e20, 1, -1e20]) = %v, %v", res, err)
	}

	// Empty iterable returns -0.0.
	empty := vm.NewArray(nil)
	res, err = vm.CallMethod(m, "sumPrecise", UndefValue(), empty)
	if err != nil || mustNum(t, res) != 0 || !math.Signbit(mustNum(t, res)) {
		t.Fatalf("Math.sumPrecise([]) should be -0.0, got %v", res)
	}

	// Non-number element throws TypeError; non-iterable throws TypeError.
	badArr := vm.NewArray([]Value{NumValue(1), vm.StringVal("2")})
	_, err = vm.CallMethod(m, "sumPrecise", UndefValue(), badArr)
	assertJSError(t, err, "TypeError", "Math.sumPrecise expects an iterable of numbers.")
	_, err = vm.CallMethod(m, "sumPrecise", UndefValue(), NumValue(123))
	assertJSError(t, err, "TypeError", "not iterable")
}

type mockRandom struct {
	val float64
	err error
}

func (r mockRandom) NextFloat64() (float64, error) {
	return r.val, r.err
}

func TestMathRandomAndFastMathOf(t *testing.T) {
	// Test fallback xorshift64 Math.random, custom RandomProvider, and FastMathOf tags.
	vm := newTestVM(t)
	m := vm.Realm.MathObj

	r1, err := vm.CallMethod(m, "random", UndefValue())
	if err != nil {
		t.Fatal(err)
	}
	v1 := mustNum(t, r1)
	if v1 < 0 || v1 >= 1 {
		t.Fatalf("Math.random() out of [0, 1): %v", v1)
	}
	r2, err := vm.CallMethod(m, "random", UndefValue())
	if err != nil || mustNum(t, r2) == v1 {
		t.Fatalf("consecutive Math.random() calls should advance RNG")
	}

	// Host random provider success and error.
	vm.Host.Random = mockRandom{val: 0.25}
	res, err := vm.CallMethod(m, "random", UndefValue())
	if err != nil || mustNum(t, res) != 0.25 {
		t.Fatalf("host random = %v, %v", res, err)
	}
	vm.Host.Random = mockRandom{err: errors.New("rng failure")}
	_, err = vm.CallMethod(m, "random", UndefValue())
	assertJSError(t, err, "Error", "rng failure")

	// FastMathOf mapping verification.
	if FastMathOf(mFloor) != FastMathFloor || FastMathOf(mImul) != FastMathImul || FastMathOf(mRandom) != FastMathNone {
		t.Fatalf("FastMathOf returned unexpected tag")
	}
	if FastMathOf(sCharCodeAt) != FastMathStrCharCodeAt {
		t.Fatalf("FastMathOf(sCharCodeAt) failed")
	}
}
