package strbuiltin

import (
	"math"
	"math/big"
	"testing"
)

var (
	negZero = math.Copysign(0, -1)
	posInf  = math.Inf(1)
	negInf  = math.Inf(-1)
	nan     = math.NaN()
)

func TestNumberConstructor(t *testing.T) {
	vm := newSetupVM()
	ctor := vm.Globals["Number"]
	conv := func(args ...Value) Value {
		t.Helper()
		v, err := vm.Call(ctor, Undefined(), args...)
		if err != nil {
			t.Fatalf("Number(%v): %v", args, err)
		}
		return v
	}
	cases := []struct {
		arg  Value
		want float64
	}{
		{Undefined(), nan},
		{Null(), 0},
		{BoolValue(true), 1},
		{BoolValue(false), 0},
		{str(""), 0},
		{str("  12.5  "), 12.5},
		{str("0x1F"), 31},
		{str("0b101"), 5},
		{str("0o17"), 15},
		{str("-Infinity"), negInf},
		{str("1e3"), 1000},
		{str("12px"), nan},
		{str("-0"), negZero},
		{BigIntValue(big.NewInt(-42)), -42},
		{BigIntValue(new(big.Int).Lsh(big.NewInt(1), 70)), math.Ldexp(1, 70)},
		{vm.NewArray([]Value{num(7)}), 7},
		{vm.NewArray(nil), 0},
		{objectWith(vm, map[string]Value{"valueOf": num(3), "toString": str("9")}), 3},
		{objectWith(vm, map[string]Value{"valueOf": ObjectValue(vm.NewObject()), "toString": str("9")}), 9},
		{objectWith(vm, map[string]Value{"valueOf": BigIntValue(big.NewInt(5))}), 5},
	}
	for _, c := range cases {
		wantNum(t, conv(c.arg), c.want, "Number("+vm.DescribeData(c.arg)+")")
	}
	wantNum(t, conv(), 0, "Number()")

	_, err := vm.Construct(ctor, num(1))
	wantError(t, err, TypeErrorName, "new Number")
	_, err = vm.Call(ctor, Undefined(), SymbolValue(&Symbol{Description: "s"}))
	wantError(t, err, TypeErrorName, "Number(Symbol)")
}

func TestNumberConstants(t *testing.T) {
	vm := newSetupVM()
	ctor := vm.Globals["Number"]
	cases := []struct {
		name string
		want float64
	}{
		{"MAX_SAFE_INTEGER", 9007199254740991},
		{"MIN_SAFE_INTEGER", -9007199254740991},
		{"MAX_VALUE", math.MaxFloat64},
		{"MIN_VALUE", 5e-324},
		{"EPSILON", math.Nextafter(1, 2) - 1},
		{"NaN", nan},
		{"POSITIVE_INFINITY", posInf},
		{"NEGATIVE_INFINITY", negInf},
	}
	o := vm.Object(ctor.Obj)
	for _, c := range cases {
		v, err := vm.Get(ctor, Key(c.name))
		if err != nil {
			t.Fatal(err)
		}
		wantNum(t, v, c.want, "Number."+c.name)
		p, ok := o.Prop(Key(c.name))
		if !ok || p.Writable || p.Enumerable || p.Configurable {
			t.Errorf("Number.%s attributes = %+v", c.name, p)
		}
	}
}

func TestNumberPredicates(t *testing.T) {
	vm := newSetupVM()
	ctor := vm.Globals["Number"]
	type row struct {
		arg                               Value
		integer, safe, finite, isNaNValue bool
	}
	rows := []row{
		{num(1), true, true, true, false},
		{num(negZero), true, true, true, false},
		{num(1.5), false, false, true, false},
		{num(9007199254740991), true, true, true, false},
		{num(9007199254740992), true, false, true, false},
		{num(-9007199254740992), true, false, true, false},
		{num(1e300), true, false, true, false},
		{num(5e-324), false, false, true, false},
		{num(posInf), false, false, false, false},
		{num(negInf), false, false, false, false},
		{num(nan), false, false, false, true},
		{str("1"), false, false, false, false},
		{str("NaN"), false, false, false, false},
		{Undefined(), false, false, false, false},
		{BoolValue(true), false, false, false, false},
		{BigIntValue(big.NewInt(1)), false, false, false, false},
	}
	for _, r := range rows {
		what := vm.DescribeData(r.arg)
		wantBool(t, call(t, vm, ctor, "isInteger", r.arg), r.integer, "isInteger("+what+")")
		wantBool(t, call(t, vm, ctor, "isSafeInteger", r.arg), r.safe, "isSafeInteger("+what+")")
		wantBool(t, call(t, vm, ctor, "isFinite", r.arg), r.finite, "isFinite("+what+")")
		wantBool(t, call(t, vm, ctor, "isNaN", r.arg), r.isNaNValue, "isNaN("+what+")")
	}
	for _, name := range []string{"isInteger", "isSafeInteger", "isFinite", "isNaN"} {
		wantBool(t, call(t, vm, ctor, name), false, name+"()")
	}
}

func TestNumberParse(t *testing.T) {
	vm := newSetupVM()
	ctor := vm.Globals["Number"]
	ints := []struct {
		args []Value
		want float64
	}{
		{[]Value{str("42")}, 42},
		{[]Value{str("  -42px")}, -42},
		{[]Value{str("+7")}, 7},
		{[]Value{str("0x1F")}, 31},
		{[]Value{str("-0xff")}, -255},
		{[]Value{str("0x1F"), num(16)}, 31},
		{[]Value{str("0x1F"), num(10)}, 0},
		{[]Value{str("101"), num(2)}, 5},
		{[]Value{str("z"), num(36)}, 35},
		{[]Value{str("Z"), num(36)}, 35},
		{[]Value{str("12"), num(0)}, 12},
		{[]Value{str("12"), Undefined()}, 12},
		{[]Value{str("12"), num(1)}, nan},
		{[]Value{str("12"), num(37)}, nan},
		{[]Value{str("12"), num(4294967306)}, 12},
		{[]Value{str("")}, nan},
		{[]Value{str("-")}, nan},
		{[]Value{str("0x")}, nan},
		{[]Value{str("abc")}, nan},
		{[]Value{str("3.99")}, 3},
		{[]Value{str("1e3")}, 1},
		{[]Value{num(-0.5)}, negZero},
		{[]Value{str("-0")}, negZero},
		{[]Value{num(1e21)}, 1},
		{[]Value{str("\u00A0\uFEFF 9")}, 9},
		{[]Value{str("9007199254740993")}, 9007199254740992},
		{[]Value{Null(), num(36)}, 1112745},
		{[]Value{}, nan},
	}
	for _, c := range ints {
		wantNum(t, call(t, vm, ctor, "parseInt", c.args...), c.want, "parseInt")
	}
	floats := []struct {
		arg  Value
		want float64
	}{
		{str("3.14abc"), 3.14},
		{str("  .5e1"), 5},
		{str("-.5"), -0.5},
		{str("1e"), 1},
		{str("1e+"), 1},
		{str("1.e2x"), 100},
		{str("Infinityx"), posInf},
		{str("-Infinity"), negInf},
		{str("+Infinity"), posInf},
		{str("infinity"), nan},
		{str("0x10"), 0},
		{str("-0"), negZero},
		{str(""), nan},
		{str("."), nan},
		{str("abc"), nan},
		{num(1e21), 1e21},
		{Undefined(), nan},
	}
	for _, c := range floats {
		wantNum(t, call(t, vm, ctor, "parseFloat", c.arg), c.want, "parseFloat("+vm.DescribeData(c.arg)+")")
	}
	sym := SymbolValue(&Symbol{Description: "s"})
	callError(t, vm, ctor, "parseInt", TypeErrorName, sym)
	callError(t, vm, ctor, "parseInt", TypeErrorName, str("1"), sym)
	callError(t, vm, ctor, "parseFloat", TypeErrorName, sym)
}

func TestNumberFormatting(t *testing.T) {
	vm := newSetupVM()
	cases := []struct {
		x    float64
		name string
		args []Value
		want string
	}{
		{1.005, "toFixed", []Value{num(2)}, "1.00"},
		{-0.0001, "toFixed", []Value{num(2)}, "-0.00"},
		{123.456, "toFixed", nil, "123"},
		{123.456, "toFixed", []Value{num(1)}, "123.5"},
		{0.5, "toFixed", []Value{num(0)}, "1"},
		{2.5, "toFixed", []Value{num(0)}, "3"},
		{-1.5, "toFixed", []Value{num(0)}, "-2"},
		{0, "toFixed", []Value{num(3)}, "0.000"},
		{negZero, "toFixed", []Value{num(1)}, "0.0"},
		{1e21, "toFixed", []Value{num(2)}, "1e+21"},
		{-1e21, "toFixed", []Value{num(2)}, "-1e+21"},
		{nan, "toFixed", []Value{num(2)}, "NaN"},
		{posInf, "toFixed", nil, "Infinity"},
		{1, "toFixed", []Value{num(2.9)}, "1.00"},
		{1, "toFixed", []Value{str("3")}, "1.000"},
		{0.1, "toFixed", []Value{num(20)}, "0.10000000000000000555"},
		{1e20, "toFixed", []Value{num(2)}, "100000000000000000000.00"},

		{123456, "toExponential", []Value{num(2)}, "1.23e+5"},
		{0, "toExponential", nil, "0e+0"},
		{123.456, "toExponential", nil, "1.23456e+2"},
		{-1.5, "toExponential", []Value{num(3)}, "-1.500e+0"},
		{0.00015, "toExponential", []Value{num(1)}, "1.5e-4"},
		{1, "toExponential", []Value{num(0)}, "1e+0"},
		{posInf, "toExponential", []Value{num(1000)}, "Infinity"},
		{negInf, "toExponential", nil, "-Infinity"},
		{nan, "toExponential", []Value{num(-1)}, "NaN"},

		{0.000123, "toPrecision", []Value{num(2)}, "0.00012"},
		{123.456, "toPrecision", []Value{num(4)}, "123.5"},
		{123.456, "toPrecision", nil, "123.456"},
		{123456, "toPrecision", []Value{num(2)}, "1.2e+5"},
		{1e21, "toPrecision", []Value{num(3)}, "1.00e+21"},
		{0, "toPrecision", []Value{num(3)}, "0.00"},
		{-1.25, "toPrecision", []Value{num(2)}, "-1.3"},
		{1e-7, "toPrecision", []Value{num(1)}, "1e-7"},
		{nan, "toPrecision", []Value{num(0)}, "NaN"},
		{posInf, "toPrecision", []Value{num(1000)}, "Infinity"},

		{255, "toString", nil, "255"},
		{255, "toString", []Value{Undefined()}, "255"},
		{255, "toString", []Value{num(10)}, "255"},
		{255, "toString", []Value{num(16)}, "ff"},
		{-255, "toString", []Value{num(16)}, "-ff"},
		{255, "toString", []Value{num(2)}, "11111111"},
		{35, "toString", []Value{num(36)}, "z"},
		{1295, "toString", []Value{str("36")}, "zz"},
		{0.5, "toString", []Value{num(2)}, "0.1"},
		{-0.75, "toString", []Value{num(2)}, "-0.11"},
		{0, "toString", []Value{num(2)}, "0"},
		{negZero, "toString", []Value{num(16)}, "0"},
		{nan, "toString", []Value{num(2)}, "NaN"},
		{posInf, "toString", []Value{num(16)}, "Infinity"},
		{negInf, "toString", []Value{num(36)}, "-Infinity"},
		{1e21, "toString", nil, "1e+21"},
		{1e-7, "toString", nil, "1e-7"},
		{255, "toString", []Value{num(16.9)}, "ff"},
	}
	for _, c := range cases {
		wantStr(t, call(t, vm, num(c.x), c.name, c.args...), c.want, NumberToString(c.x)+"."+c.name)
	}
	ranges := []struct {
		name string
		arg  Value
	}{
		{"toFixed", num(101)},
		{"toFixed", num(-1)},
		{"toFixed", num(posInf)},
		{"toExponential", num(101)},
		{"toExponential", num(-1)},
		{"toPrecision", num(0)},
		{"toPrecision", num(101)},
		{"toString", num(1)},
		{"toString", num(37)},
		{"toString", num(0)},
		{"toString", num(nan)},
		{"toString", Null()},
	}
	for _, c := range ranges {
		callError(t, vm, num(1), c.name, RangeErrorName, c.arg)
	}
	callError(t, vm, num(1), "toFixed", TypeErrorName, SymbolValue(&Symbol{Description: "s"}))

	digits := objectWith(vm, map[string]Value{"valueOf": num(3)})
	wantStr(t, call(t, vm, num(1), "toFixed", digits), "1.000", "toFixed converts an object")
	wantStr(t, call(t, vm, num(1), "toPrecision", digits), "1.00", "toPrecision converts an object")
	wantStr(t, call(t, vm, num(1), "toExponential", digits), "1.000e+0", "toExponential converts an object")
	wantStr(t, call(t, vm, num(10), "toString", objectWith(vm, map[string]Value{"valueOf": num(2)})), "1010",
		"toString converts an object")
}

func TestNumberValueOfAndReceivers(t *testing.T) {
	vm := newSetupVM()
	wantNum(t, call(t, vm, num(-2.5), "valueOf"), -2.5, "valueOf")
	wantNum(t, call(t, vm, num(nan), "valueOf"), nan, "NaN.valueOf")
	proto := ObjectValue(vm.Realm.NumberProto)
	for _, name := range []string{"toFixed", "toExponential", "toPrecision", "toString", "valueOf", "toLocaleString"} {
		for _, this := range []Value{str("1"), Undefined(), Null(), BoolValue(true), ObjectValue(vm.NewObject()),
			BigIntValue(big.NewInt(1))} {
			_, err := callWith(vm, proto, name, this)
			wantError(t, err, TypeErrorName, name+" on "+vm.DescribeData(this))
		}
	}
}

func TestNumberToLocaleString(t *testing.T) {
	vm := newSetupVM()
	wantStr(t, call(t, vm, num(1234.5), "toLocaleString"), "1234.5", "toLocaleString without a provider")
	wantStr(t, call(t, vm, num(1234.5), "toLocaleString", str("de")), "1234.5", "toLocaleString ignores locales")

	rec := &recordingCollator{}
	vm.Locale = rec
	wantStr(t, call(t, vm, num(1234.5), "toLocaleString"), "#1234.5", "toLocaleString through the provider")
	if rec.tags != nil {
		t.Errorf("tags = %v", rec.tags)
	}
	wantStr(t, call(t, vm, num(1), "toLocaleString", str("de-DE")), "#1", "toLocaleString with a locale")
	if len(rec.tags) != 1 || rec.tags[0] != "de-DE" {
		t.Errorf("tags = %v", rec.tags)
	}
	tag := objectWith(vm, map[string]Value{"toString": str("fr")})
	call(t, vm, num(1), "toLocaleString", vm.NewArray([]Value{str("en"), tag}))
	if len(rec.tags) != 2 || rec.tags[0] != "en" || rec.tags[1] != "fr" {
		t.Errorf("tags = %v", rec.tags)
	}
	callError(t, vm, num(-1), "toLocaleString", RangeErrorName)
	callError(t, vm, num(1), "toLocaleString", TypeErrorName, vm.NewArray([]Value{SymbolValue(&Symbol{})}))
}

func TestMathConstants(t *testing.T) {
	vm := newSetupVM()
	m := ObjectValue(vm.Realm.Math)
	if vm.Globals["Math"] != m {
		t.Fatalf("Math global = %#v", vm.Globals["Math"])
	}
	cases := []struct {
		name string
		want float64
	}{
		{"PI", 3.141592653589793},
		{"E", 2.718281828459045},
		{"LN2", 0.6931471805599453},
		{"LN10", 2.302585092994046},
		{"LOG2E", 1.4426950408889634},
		{"LOG10E", 0.4342944819032518},
		{"SQRT2", 1.4142135623730951},
		{"SQRT1_2", 0.7071067811865476},
	}
	o := vm.Object(m.Obj)
	for _, c := range cases {
		v, err := vm.Get(m, Key(c.name))
		if err != nil {
			t.Fatal(err)
		}
		wantNum(t, v, c.want, "Math."+c.name)
		if p, ok := o.Prop(Key(c.name)); !ok || p.Writable || p.Enumerable || p.Configurable {
			t.Errorf("Math.%s attributes = %+v", c.name, p)
		}
	}
	lengths := map[string]int{"max": 2, "min": 2, "hypot": 2, "atan2": 2, "pow": 2, "imul": 2, "random": 0, "abs": 1}
	for name, want := range lengths {
		fn, _ := vm.Get(m, Key(name))
		if f := vm.Object(fn.Obj); f == nil || f.Length != want || f.Name != name {
			t.Errorf("Math.%s = %+v, want length %d", name, f, want)
		}
	}
	fast := map[string]FastMath{"floor": FastFloor, "imul": FastImul, "max": FastMax, "acos": FastNone}
	for name, want := range fast {
		fn, _ := vm.Get(m, Key(name))
		if got := vm.Object(fn.Obj).Fast; got != want {
			t.Errorf("Math.%s fast path = %v, want %v", name, got, want)
		}
	}
}

func TestMathFunctions(t *testing.T) {
	vm := newSetupVM()
	m := ObjectValue(vm.Realm.Math)
	cases := []struct {
		name string
		args []float64
		want float64
	}{
		{"abs", []float64{-3}, 3},
		{"abs", []float64{negZero}, 0},
		{"abs", []float64{negInf}, posInf},
		{"abs", []float64{nan}, nan},
		{"abs", nil, nan},
		{"acos", []float64{1}, 0},
		{"acos", []float64{-1}, math.Pi},
		{"acos", []float64{2}, nan},
		{"acosh", []float64{1}, 0},
		{"acosh", []float64{0.5}, nan},
		{"acosh", []float64{posInf}, posInf},
		{"asin", []float64{negZero}, negZero},
		{"asin", []float64{1}, math.Pi / 2},
		{"asin", []float64{1.1}, nan},
		{"asinh", []float64{negZero}, negZero},
		{"asinh", []float64{negInf}, negInf},
		{"atan", []float64{posInf}, math.Pi / 2},
		{"atan", []float64{negZero}, negZero},
		{"atan2", []float64{0, negZero}, math.Pi},
		{"atan2", []float64{negZero, negZero}, -math.Pi},
		{"atan2", []float64{negZero, 0}, negZero},
		{"atan2", []float64{1, 0}, math.Pi / 2},
		{"atan2", []float64{posInf, posInf}, math.Pi / 4},
		{"atan2", []float64{1}, nan},
		{"atanh", []float64{1}, posInf},
		{"atanh", []float64{-1}, negInf},
		{"atanh", []float64{negZero}, negZero},
		{"atanh", []float64{2}, nan},
		{"cbrt", []float64{-8}, -2},
		{"cbrt", []float64{negZero}, negZero},
		{"cbrt", []float64{posInf}, posInf},
		{"ceil", []float64{-0.5}, negZero},
		{"ceil", []float64{1.1}, 2},
		{"ceil", []float64{negInf}, negInf},
		{"clz32", []float64{0}, 32},
		{"clz32", []float64{1}, 31},
		{"clz32", []float64{-1}, 0},
		{"clz32", []float64{0x100000000}, 32},
		{"clz32", []float64{nan}, 32},
		{"clz32", []float64{0.5}, 32},
		{"cos", []float64{0}, 1},
		{"cos", []float64{posInf}, nan},
		{"cosh", []float64{0}, 1},
		{"cosh", []float64{negInf}, posInf},
		{"exp", []float64{0}, 1},
		{"exp", []float64{negInf}, 0},
		{"exp", []float64{1}, math.E},
		{"expm1", []float64{negZero}, negZero},
		{"expm1", []float64{negInf}, -1},
		{"floor", []float64{-0.5}, -1},
		{"floor", []float64{negZero}, negZero},
		{"floor", []float64{1.9}, 1},
		{"fround", []float64{5.5}, 5.5},
		{"fround", []float64{5.05}, 5.050000190734863},
		{"fround", []float64{1e40}, posInf},
		{"fround", []float64{negZero}, negZero},
		{"fround", []float64{nan}, nan},
		{"f16round", []float64{5.05}, 5.05078125},
		{"f16round", []float64{65504}, 65504},
		{"f16round", []float64{65520}, posInf},
		{"f16round", []float64{5.960464477539063e-8}, 5.960464477539063e-8},
		{"f16round", []float64{2.9802322387695312e-8}, 0},
		{"f16round", []float64{negZero}, negZero},
		{"f16round", []float64{nan}, nan},
		{"hypot", nil, 0},
		{"hypot", []float64{-3}, 3},
		{"hypot", []float64{3, 4}, 5},
		{"hypot", []float64{1, 2, 2}, 3},
		{"hypot", []float64{0, 0, 0}, 0},
		{"hypot", []float64{1, 1, 1, 1}, 2},
		{"hypot", []float64{0, 0, 0, 0}, 0},
		{"hypot", []float64{nan, posInf}, posInf},
		{"hypot", []float64{nan, 1}, nan},
		{"hypot", []float64{negZero}, 0},
		{"imul", []float64{3, 4}, 12},
		{"imul", []float64{-5, 12}, -60},
		{"imul", []float64{0xffffffff, 5}, -5},
		{"imul", []float64{0xfffffffe, 5}, -10},
		{"imul", []float64{1}, 0},
		{"log", []float64{1}, 0},
		{"log", []float64{0}, negInf},
		{"log", []float64{-1}, nan},
		{"log", []float64{math.E}, 1},
		{"log1p", []float64{-1}, negInf},
		{"log1p", []float64{negZero}, negZero},
		{"log1p", []float64{-2}, nan},
		{"log10", []float64{1000}, 3},
		{"log10", []float64{negZero}, negInf},
		{"log2", []float64{8}, 3},
		{"log2", []float64{0.5}, -1},
		{"max", nil, negInf},
		{"max", []float64{1, 3, 2}, 3},
		{"max", []float64{negZero, 0}, 0},
		{"max", []float64{0, negZero}, 0},
		{"max", []float64{negZero, negZero}, negZero},
		{"max", []float64{nan, 1}, nan},
		{"max", []float64{1, nan, 2}, nan},
		{"min", nil, posInf},
		{"min", []float64{1, 3, 2}, 1},
		{"min", []float64{0, negZero}, negZero},
		{"min", []float64{negZero, 0}, negZero},
		{"min", []float64{1, nan}, nan},
		{"pow", []float64{2, 10}, 1024},
		{"pow", []float64{nan, 0}, 1},
		{"pow", []float64{nan, negZero}, 1},
		{"pow", []float64{1, posInf}, nan},
		{"pow", []float64{-1, negInf}, nan},
		{"pow", []float64{1, nan}, nan},
		{"pow", []float64{nan, 1}, nan},
		{"pow", []float64{-8, 1.0 / 3}, nan},
		{"pow", []float64{negZero, -1}, negInf},
		{"pow", []float64{negZero, 3}, negZero},
		{"pow", []float64{0, -1}, posInf},
		{"pow", []float64{negInf, 3}, negInf},
		{"pow", []float64{0.5, posInf}, 0},
		{"pow", []float64{2}, nan},
		{"round", []float64{2.5}, 3},
		{"round", []float64{-2.5}, -2},
		{"round", []float64{-2.6}, -3},
		{"round", []float64{-0.4}, negZero},
		{"round", []float64{-0.5}, negZero},
		{"round", []float64{negZero}, negZero},
		{"round", []float64{0.49999999999999994}, 0},
		{"round", []float64{4503599627370495.5}, 4503599627370496},
		{"round", []float64{-4503599627370495.5}, -4503599627370495},
		{"round", []float64{nan}, nan},
		{"round", []float64{posInf}, posInf},
		{"sign", []float64{-3}, -1},
		{"sign", []float64{3}, 1},
		{"sign", []float64{negZero}, negZero},
		{"sign", []float64{0}, 0},
		{"sign", []float64{nan}, nan},
		{"sign", []float64{negInf}, -1},
		{"sin", []float64{negZero}, negZero},
		{"sin", []float64{negInf}, nan},
		{"sinh", []float64{negZero}, negZero},
		{"sinh", []float64{posInf}, posInf},
		{"sqrt", []float64{16}, 4},
		{"sqrt", []float64{negZero}, negZero},
		{"sqrt", []float64{-1}, nan},
		{"sqrt", []float64{posInf}, posInf},
		{"tan", []float64{negZero}, negZero},
		{"tan", []float64{posInf}, nan},
		{"tanh", []float64{posInf}, 1},
		{"tanh", []float64{negInf}, -1},
		{"tanh", []float64{negZero}, negZero},
		{"trunc", []float64{-0.5}, negZero},
		{"trunc", []float64{4.7}, 4},
		{"trunc", []float64{-4.7}, -4},
		{"trunc", []float64{negInf}, negInf},
	}
	for _, c := range cases {
		args := make([]Value, len(c.args))
		for i, a := range c.args {
			args[i] = num(a)
		}
		wantNum(t, call(t, vm, m, c.name, args...), c.want, "Math."+c.name)
	}
}

func TestMathConversions(t *testing.T) {
	vm := newSetupVM()
	m := ObjectValue(vm.Realm.Math)
	three := objectWith(vm, map[string]Value{"valueOf": num(-3)})
	wantNum(t, call(t, vm, m, "abs", three), 3, "Math.abs(object)")
	wantNum(t, call(t, vm, m, "abs", str("-2")), 2, "Math.abs(string)")
	wantNum(t, call(t, vm, m, "floor", Null()), 0, "Math.floor(null)")
	wantNum(t, call(t, vm, m, "ceil", BoolValue(true)), 1, "Math.ceil(true)")
	wantNum(t, call(t, vm, m, "sqrt", Undefined()), nan, "Math.sqrt(undefined)")
	wantNum(t, call(t, vm, m, "pow", three, num(2)), 9, "Math.pow(object, 2)")
	wantNum(t, call(t, vm, m, "pow", num(2), str("3")), 8, "Math.pow(2, '3')")
	wantNum(t, call(t, vm, m, "atan2", num(0), three), math.Pi, "Math.atan2(0, object)")
	wantNum(t, call(t, vm, m, "imul", three, three), 9, "Math.imul(object, object)")
	wantNum(t, call(t, vm, m, "max", three, str("7"), BoolValue(true)), 7, "Math.max with conversions")
	wantNum(t, call(t, vm, m, "min", three, vm.NewArray(nil)), -3, "Math.min with conversions")
	wantNum(t, call(t, vm, m, "hypot", three, str("4")), 5, "Math.hypot with conversions")

	// Every argument converts before any is examined, so a NaN early does not skip a later conversion's error.
	sym := SymbolValue(&Symbol{Description: "s"})
	for _, name := range []string{"max", "min", "hypot"} {
		callError(t, vm, m, name, TypeErrorName, num(nan), sym)
	}
	for _, name := range []string{"abs", "floor", "round", "sign", "clz32", "fround"} {
		callError(t, vm, m, name, TypeErrorName, sym)
	}
	for _, name := range []string{"pow", "atan2", "imul"} {
		callError(t, vm, m, name, TypeErrorName, num(1), sym)
		callError(t, vm, m, name, TypeErrorName, three, sym)
	}
	callError(t, vm, m, "abs", TypeErrorName, BigIntValue(big.NewInt(1)))
	bad := objectWith(vm, map[string]Value{"valueOf": ObjectValue(vm.NewObject()), "toString": ObjectValue(vm.NewObject())})
	callError(t, vm, m, "abs", TypeErrorName, bad)
}

// fixedRandom is a RandomSource that returns its values in turn, then fails.
type fixedRandom struct{ values []float64 }

func (r *fixedRandom) NextFloat64() (float64, error) {
	if len(r.values) == 0 {
		return 0, errExhausted
	}
	v := r.values[0]
	r.values = r.values[1:]
	return v, nil
}

var errExhausted = &JSError{Name: ErrorName, Message: "exhausted"}

func TestMathRandom(t *testing.T) {
	vm := newSetupVM()
	m := ObjectValue(vm.Realm.Math)
	seen := map[float64]bool{}
	for range 1000 {
		r := call(t, vm, m, "random")
		if r.Kind != KindNum || r.Num < 0 || r.Num >= 1 {
			t.Fatalf("Math.random = %v", r.Num)
		}
		seen[r.Num] = true
	}
	if len(seen) < 990 {
		t.Errorf("Math.random repeated itself: %d distinct values", len(seen))
	}

	a, b := newSetupVM(), newSetupVM()
	for range 5 {
		if x, y := call(t, a, ObjectValue(a.Realm.Math), "random"), call(t, b, ObjectValue(b.Realm.Math), "random"); x.Num != y.Num {
			t.Fatalf("same seed diverged: %v vs %v", x.Num, y.Num)
		}
	}
	vm.RNG = 0
	if r := call(t, vm, m, "random"); r.Num < 0 || r.Num >= 1 || vm.RNG == 0 {
		t.Errorf("zero state: Math.random = %v, state %d", r.Num, vm.RNG)
	}

	vm.Random = &fixedRandom{values: []float64{0.25}}
	wantNum(t, call(t, vm, m, "random"), 0.25, "Math.random from the source")
	callError(t, vm, m, "random", ErrorName)
}

func TestMathSumPrecise(t *testing.T) {
	vm := newSetupVM()
	m := ObjectValue(vm.Realm.Math)
	nums := func(xs ...float64) Value {
		items := make([]Value, len(xs))
		for i, x := range xs {
			items[i] = num(x)
		}
		return vm.NewArray(items)
	}
	cases := []struct {
		in   Value
		want float64
	}{
		{nums(), negZero},
		{nums(negZero, negZero), negZero},
		{nums(negZero, 0), 0},
		{nums(1, 2, 3), 6},
		{nums(1e20, 0.1, -1e20), 0.1},
		{nums(0.1, 0.2, 0.3), 0.6},
		{nums(posInf, 1), posInf},
		{nums(posInf, negInf), nan},
		{nums(nan, 1), nan},
		{nums(math.MaxFloat64, math.MaxFloat64), posInf},
		{nums(math.MaxFloat64, math.MaxFloat64, -math.MaxFloat64), math.MaxFloat64},
	}
	for _, c := range cases {
		wantNum(t, call(t, vm, m, "sumPrecise", c.in), c.want, "Math.sumPrecise")
	}
	callError(t, vm, m, "sumPrecise", TypeErrorName, vm.NewArray([]Value{num(1), str("2")}))
	callError(t, vm, m, "sumPrecise", InvalidDataValueName, num(1))
	callError(t, vm, m, "sumPrecise", InvalidDataValueName)
	callError(t, vm, m, "sumPrecise", TypeErrorName, str("12"))
	vm.MaxArrayLength = 1
	callError(t, vm, m, "sumPrecise", RangeErrorName, nums(1, 2))
}
