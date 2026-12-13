package strbuiltin

import (
	"math"
	"math/big"
	"testing"
)

func TestStringToNumberEdges(t *testing.T) {
	cases := []struct {
		in   string
		want float64
	}{
		{"", 0}, {" \t\n\u00a0\ufeff ", 0}, {"0", 0}, {"-0", negZero}, {"+0", 0}, {"00", 0}, {"007", 7},
		{"0x", nan}, {"0X1f", 31}, {"0xG", nan}, {"0o", nan}, {"0O17", 15}, {"0o8", nan}, {"0b", nan}, {"0B101", 5},
		{"0b102", nan}, {"-0x10", nan}, {"+0x10", nan}, {"0x" + "f" + "ffffffffffffffffffff", 0x1p84 - 1}, {"0z1", nan},
		{"Infinity", posInf}, {"+Infinity", posInf}, {"-Infinity", negInf}, {"infinity", nan}, {"Infinityx", nan},
		{"INFINITY", nan}, {".5", 0.5}, {"5.", 5}, {".", nan}, {"+.5e+2", 50}, {"-.5E-1", -0.05}, {"1e", nan},
		{"1e+", nan}, {"1e-", nan}, {"e5", nan}, {"1e400", posInf}, {"-1e400", negInf}, {"1e-400", 0},
		{"-1e-400", negZero}, {"1_000", nan}, {"1.2.3", nan}, {"12px", nan}, {"+", nan}, {"-", nan}, {"++1", nan},
		{"0.1", 0.1}, {"  -12.5e1  ", -125}, {"9007199254740993", 9007199254740992}, {"1,5", nan},
	}
	for _, c := range cases {
		if got := StringToNumber(c.in); !sameValue(got, c.want) {
			t.Errorf("StringToNumber(%q) = %v, want %v", c.in, got, c.want)
		}
	}
	for _, c := range []struct {
		c byte
		d int
	}{{'0', 0}, {'9', 9}, {'a', 10}, {'z', 35}, {'A', 10}, {'Z', 35}, {'/', -1}, {':', -1}, {'@', -1}, {'[', -1},
		{'`', -1}, {'{', -1}} {
		if got := digitValue(c.c); got != c.d {
			t.Errorf("digitValue(%q) = %d, want %d", c.c, got, c.d)
		}
	}
}

func TestNumberParseEdges(t *testing.T) {
	vm := newSetupVM()
	n := vm.Globals["Number"]
	parseInt := func(args ...Value) Value { t.Helper(); return call(t, vm, n, "parseInt", args...) }
	parseFloat := func(args ...Value) Value { t.Helper(); return call(t, vm, n, "parseFloat", args...) }
	wantNum(t, parseInt(str("zzzzzzzzzzzzz"), num(36)), 170581728179578200000, "parseInt(13 z, 36)")
	wantNum(t, parseInt(str("11111111111111111111111111111111111111111111111111111111"), num(2)), 0x1p56-1,
		"parseInt(56 ones, 2)")
	wantNum(t, parseInt(str("123456789012345678901"), num(10)), 123456789012345678901, "parseInt(21 digits)")
	wantNum(t, parseInt(str("1234567890")), 1234567890, "parseInt(10 digits)")
	for _, s := range []string{"", "-", "+", ".", "e5", "-.e1", "x"} {
		wantNum(t, parseFloat(str(s)), nan, "parseFloat("+quoteString(s)+")")
	}
	wantNum(t, parseFloat(str("-Infinityx")), negInf, "parseFloat(-Infinityx)")
	wantNum(t, parseFloat(str("+Infinity")), posInf, "parseFloat(+Infinity)")
	wantNum(t, parseFloat(str("1e400x")), posInf, "parseFloat(1e400x)")
	wantNum(t, parseFloat(str("-1e-400")), negZero, "parseFloat(-1e-400)")
	wantNum(t, parseFloat(str("  3.5e+1px")), 35, "parseFloat(3.5e+1px)")
	wantNum(t, parseFloat(str("1e+")), 1, "parseFloat(1e+)")
}

func TestNumberMethodArgumentErrors(t *testing.T) {
	vm := newSetupVM()
	proto := ObjectValue(vm.Realm.NumberProto)
	sym := SymbolValue(&Symbol{Description: "s"})
	throwing := ObjectValue(vm.NewObject())
	vm.Define(throwing.Obj, Key("valueOf"), nativeFn(vm, func(Value, []Value) (Value, error) {
		return Undefined(), vm.SyntaxError("valueOf")
	}))
	for _, name := range []string{"toFixed", "toString", "toExponential", "toPrecision"} {
		_, err := callMethod(vm, num(1.5), name, throwing)
		wantError(t, err, SyntaxErrorName, name+"(throwing)")
		_, err = callMethod(vm, num(1.5), name, sym)
		wantError(t, err, TypeErrorName, name+"(symbol)")
		_, err = callMethod(vm, num(1.5), name, BigIntValue(big.NewInt(2)))
		wantError(t, err, TypeErrorName, name+"(bigint)")
		for _, this := range []Value{str("1"), Undefined(), BoolValue(true), ObjectValue(vm.NewObject())} {
			_, err := callWith(vm, proto, name, this)
			wantError(t, err, TypeErrorName, name+" on "+vm.DescribeData(this))
		}
	}
	for _, name := range []string{"valueOf", "toLocaleString"} {
		_, err := callWith(vm, proto, name, str("1"))
		wantError(t, err, TypeErrorName, name+" on a string")
	}
	two := objectWith(vm, map[string]Value{"valueOf": num(2)})
	wantStr(t, call(t, vm, num(1.255), "toFixed", two), "1.25", "toFixed(object)")
	wantStr(t, call(t, vm, num(255), "toString", objectWith(vm, map[string]Value{"valueOf": num(16)})), "ff",
		"toString(object)")
	wantStr(t, call(t, vm, num(255), "toString", num(16.9)), "ff", "toString(16.9)")
	wantStr(t, call(t, vm, num(255), "toString", Undefined()), "255", "toString(undefined)")
	wantStr(t, call(t, vm, num(-255.5), "toString", num(2)), "-11111111.1", "toString(2) negative")
	for _, r := range []float64{1, 37, nan, posInf} {
		callError(t, vm, num(1), "toString", RangeErrorName, num(r))
	}
	wantStr(t, call(t, vm, num(-0.0001), "toFixed", num(2)), "-0.00", "toFixed keeps the sign")
	wantStr(t, call(t, vm, num(1e21), "toFixed", num(2)), "1e+21", "toFixed(1e21)")
	wantStr(t, call(t, vm, num(-1e21), "toFixed", num(2)), "-1e+21", "toFixed(-1e21)")
	wantStr(t, call(t, vm, num(nan), "toFixed", num(2)), "NaN", "NaN.toFixed")
	wantStr(t, call(t, vm, num(2.5), "toFixed", num(nan)), "3", "toFixed(NaN)")
	wantStr(t, call(t, vm, num(2.5), "toFixed", num(100)), "2.5"+zeros(99), "toFixed(100)")
	callError(t, vm, num(1), "toFixed", RangeErrorName, num(101))
	callError(t, vm, num(1), "toFixed", RangeErrorName, num(-1))
	wantStr(t, call(t, vm, num(posInf), "toExponential", num(500)), "Infinity", "Infinity.toExponential(500)")
	callError(t, vm, num(1), "toExponential", RangeErrorName, num(101))
	callError(t, vm, num(1), "toExponential", RangeErrorName, num(-1))
	wantStr(t, call(t, vm, num(nan), "toPrecision", num(0)), "NaN", "NaN.toPrecision(0)")
	callError(t, vm, num(1), "toPrecision", RangeErrorName, num(0))
	callError(t, vm, num(1), "toPrecision", RangeErrorName, num(101))
	wantStr(t, call(t, vm, num(123.456), "toPrecision", Undefined()), "123.456", "toPrecision(undefined)")
	wantStr(t, call(t, vm, num(123.456), "toPrecision", num(2)), "1.2e+2", "toPrecision(2)")

	vm.Locale = &recordingCollator{}
	throwingString := ObjectValue(vm.NewObject())
	vm.Define(throwingString.Obj, Key("toString"), nativeFn(vm, func(Value, []Value) (Value, error) {
		return Undefined(), vm.SyntaxError("toString")
	}))
	_, err := callMethod(vm, num(1), "toLocaleString", sym)
	wantError(t, err, TypeErrorName, "toLocaleString(symbol)")
	_, err = callMethod(vm, num(1), "toLocaleString", vm.NewArray([]Value{throwingString}))
	wantError(t, err, SyntaxErrorName, "toLocaleString([throwing])")
	badList := ObjectValue(vm.NewObject())
	vm.DefineGetter(badList.Obj, Key("length"), nativeFn(vm, func(Value, []Value) (Value, error) {
		return Undefined(), vm.SyntaxError("length")
	}))
	_, err = callMethod(vm, num(1), "toLocaleString", badList)
	wantError(t, err, SyntaxErrorName, "toLocaleString(throwing list)")
	_, err = callMethod(vm, num(-1), "toLocaleString")
	wantError(t, err, RangeErrorName, "toLocaleString provider error")
	wantStr(t, call(t, vm, num(2), "toLocaleString", vm.NewArray([]Value{str("de"), num(5)})), "#2",
		"toLocaleString(list)")
}

func zeros(n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = '0'
	}
	return string(b)
}

func TestMathArgumentConversions(t *testing.T) {
	vm := newSetupVM()
	m := ObjectValue(vm.Realm.Math)
	sym := SymbolValue(&Symbol{Description: "s"})
	order := []string{}
	tracked := func(name string, v float64) Value {
		o := ObjectValue(vm.NewObject())
		vm.Define(o.Obj, Key("valueOf"), nativeFn(vm, func(Value, []Value) (Value, error) {
			order = append(order, name)
			return num(v), nil
		}))
		return o
	}
	wantNum(t, call(t, vm, m, "pow", tracked("x", 2), tracked("y", 10)), 1024, "pow(objects)")
	wantNum(t, call(t, vm, m, "pow", num(3), tracked("y", 2)), 9, "pow(3, object)")
	wantNum(t, call(t, vm, m, "atan2", tracked("x", 0), num(-1)), math.Pi, "atan2(object, -1)")
	if len(order) != 4 || order[0] != "x" || order[1] != "y" {
		t.Errorf("conversion order = %q", order)
	}
	wantNum(t, call(t, vm, m, "imul", str("3"), BoolValue(true)), 3, "imul('3', true)")
	wantNum(t, call(t, vm, m, "imul", num(0xffffffff), num(5)), -5, "imul wraps")
	wantNum(t, call(t, vm, m, "pow", num(1), num(posInf)), nan, "pow(1, Infinity)")
	wantNum(t, call(t, vm, m, "pow", num(-1), num(negInf)), nan, "pow(-1, -Infinity)")
	wantNum(t, call(t, vm, m, "pow", num(nan), num(0)), 1, "pow(NaN, 0)")
	wantNum(t, call(t, vm, m, "pow", num(nan), num(1)), nan, "pow(NaN, 1)")
	wantNum(t, call(t, vm, m, "pow", num(2), num(nan)), nan, "pow(2, NaN)")
	wantNum(t, call(t, vm, m, "pow", num(2)), nan, "pow(2)")
	wantNum(t, call(t, vm, m, "abs", vm.NewArray([]Value{num(-3)})), 3, "abs([-3])")
	wantNum(t, call(t, vm, m, "abs", vm.NewArray(nil)), 0, "abs([])")
	wantNum(t, call(t, vm, m, "abs"), nan, "abs()")
	for _, name := range []string{"pow", "atan2", "imul"} {
		callError(t, vm, m, name, TypeErrorName, num(1), sym)
		callError(t, vm, m, name, TypeErrorName, sym, num(1))
		callError(t, vm, m, name, TypeErrorName, ObjectValue(vm.NewObject()), sym)
		callError(t, vm, m, name, TypeErrorName, BigIntValue(big.NewInt(1)), num(1))
		callError(t, vm, m, name, TypeErrorName, objectWith(vm, map[string]Value{"valueOf": sym}), num(1))
	}
	callError(t, vm, m, "abs", TypeErrorName, objectWith(vm, map[string]Value{"valueOf": sym}))
	callError(t, vm, m, "abs", TypeErrorName, sym)
	for _, c := range []struct {
		x, y, want float64
	}{{0, 0, 1}, {nan, 0, 1}, {nan, negZero, 1}, {2, nan, nan}, {1, nan, nan}, {1, posInf, nan}, {-1, posInf, nan},
		{1, negInf, nan}, {-1, negInf, nan}, {nan, 2, nan}, {2, 3, 8}, {-8, 1.0 / 3, nan}, {0.5, posInf, 0},
		{negZero, -1, negInf}, {negZero, 3, negZero}} {
		if got := jsPow(c.x, c.y); !sameValue(got, c.want) {
			t.Errorf("jsPow(%v, %v) = %v, want %v", c.x, c.y, got, c.want)
		}
	}
}

func TestToUint32AndInteger(t *testing.T) {
	for _, c := range []struct{ in, want float64 }{
		{nan, 0}, {0, 0}, {negZero, 0}, {posInf, posInf}, {negInf, negInf}, {1.9, 1}, {-1.9, -1},
	} {
		if got := toInteger(c.in); !sameValue(got, c.want) {
			t.Errorf("toInteger(%v) = %v, want %v", c.in, got, c.want)
		}
	}
	for _, c := range []struct {
		in   float64
		want uint32
	}{{nan, 0}, {posInf, 0}, {negInf, 0}, {0, 0}, {-1, 0xffffffff}, {4294967296, 0}, {4294967297.7, 1},
		{-4294967297, 0xffffffff}, {1e20, 1661992960}, {-1.5, 0xffffffff}} {
		if got := toUint32(c.in); got != c.want {
			t.Errorf("toUint32(%v) = %d, want %d", c.in, got, c.want)
		}
	}
}
