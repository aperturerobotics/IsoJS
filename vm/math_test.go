package vm

import (
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
)

var negZero = math.Copysign(0, -1)

// sameFloat reports whether a and b are the same float, treating NaN as equal
// to NaN and distinguishing +0 from -0.
func sameFloat(a, b float64) bool {
	if math.IsNaN(a) || math.IsNaN(b) {
		return math.IsNaN(a) && math.IsNaN(b)
	}
	return a == b && math.Signbit(a) == math.Signbit(b)
}

func TestJsRem(t *testing.T) {
	inf := math.Inf(1)
	cases := []struct {
		name string
		x, y float64
		want float64
	}{
		{"fast path", 17, 5, 2},
		{"power of two", 13, 8, 5},
		{"power of two one", 13, 1, 0},
		{"positive zero dividend", 0, 3, 0},
		{"negative zero dividend", negZero, 3, negZero},
		{"negative dividend", -7, 3, -1},
		{"negative divisor", 7, -3, 1},
		{"negative exact zero", -6, 3, negZero},
		{"positive exact zero", 6, -3, 0},
		{"zero divisor", 5, 0, math.NaN()},
		{"NaN dividend", math.NaN(), 2, math.NaN()},
		{"NaN divisor", 2, math.NaN(), math.NaN()},
		{"infinite dividend", inf, 2, math.NaN()},
		{"infinite divisor", 5, inf, 5},
		{"negative infinite divisor", -5, math.Inf(-1), -5},
		{"fractional", 5.5, 2, 1.5},
		{"negative fractional", -5.5, 2, -1.5},
		{"large integers", 1e17, 7, math.Mod(1e17, 7)},
		{"beyond int32", 4294967301, 4294967296, 5},
		{"beyond 2^53", 2.4e18 + 4096, 2147483648, math.Mod(2.4e18+4096, 2147483648)},
		{"negative beyond 2^53", -2.4e18, 2147483648, math.Mod(-2.4e18, 2147483648)},
		{"beyond 2^53 exact zero", -math.Ldexp(1, 60), 1024, negZero},
		{"min int64", -math.Ldexp(1, 63), 3, math.Mod(-math.Ldexp(1, 63), 3)},
		{"at 2^63", math.Ldexp(1, 63), 7, math.Mod(math.Ldexp(1, 63), 7)},
		{"large divisor", 1e18, 3e17, math.Mod(1e18, 3e17)},
	}
	for _, c := range cases {
		if got := JsRem(c.x, c.y); !sameFloat(got, c.want) {
			t.Errorf("%s: JsRem(%v, %v) = %v, want %v", c.name, c.x, c.y, got, c.want)
		}
	}
}

func TestJsRemMatchesMod(t *testing.T) {
	// Integral operands across every magnitude up to 2^63 agree with math.Mod,
	// including the sign of a zero result.
	seed := uint64(0x9e3779b97f4a7c15)
	next := func() float64 {
		seed ^= seed << 13
		seed ^= seed >> 7
		seed ^= seed << 17
		f := math.Trunc(math.Ldexp(float64(seed>>11), int(seed%64)-53))
		if seed&1 != 0 {
			f = -f
		}
		return f
	}
	for range 20000 {
		x, y := next(), next()
		if y == 0 {
			continue
		}
		if got, want := JsRem(x, y), math.Mod(x, y); !sameFloat(got, want) {
			t.Fatalf("JsRem(%v, %v) = %v, want %v", x, y, got, want)
		}
	}

	// Divisors of either sign whose magnitude is a power of two take the
	// mask, which must agree too, for dividends of every magnitude and sign.
	for range 2000 {
		x := next()
		for k := range 63 {
			for _, y := range []float64{math.Ldexp(1, k), -math.Ldexp(1, k)} {
				if got, want := JsRem(x, y), math.Mod(x, y); !sameFloat(got, want) {
					t.Fatalf("JsRem(%v, %v) = %v, want %v", x, y, got, want)
				}
			}
		}
	}
}

func TestJsPow(t *testing.T) {
	inf := math.Inf(1)
	cases := []struct {
		name string
		x, y float64
		want float64
	}{
		{"small int", 2, 10, 1024},
		{"zero exponent", 7, 0, 1},
		{"NaN to zero", math.NaN(), 0, 1},
		{"negative base odd", -2, 3, -8},
		{"negative base even", -2, 4, 16},
		{"negative zero odd", negZero, 3, negZero},
		{"negative exponent", 2, -2, 0.25},
		{"fractional exponent", 8, 1.0 / 3, math.Pow(8, 1.0/3)},
		{"large exponent", 2, 1001, math.Pow(2, 1001)},
		{"NaN exponent", 1, math.NaN(), math.NaN()},
		{"one to infinity", 1, inf, math.NaN()},
		{"minus one to infinity", -1, math.Inf(-1), math.NaN()},
		{"sqrt", 9, 0.5, 3},
		{"sqrt of zero", negZero, 0.5, 0},
		{"sqrt of -inf", math.Inf(-1), 0.5, inf},
		{"sqrt of negative", -4, 0.5, math.NaN()},
		{"inverse sqrt", 4, -0.5, 0.5},
		{"inverse sqrt of zero", 0, -0.5, inf},
		{"inverse sqrt of inf", inf, -0.5, 0},
		{"inf to positive", inf, 2, inf},
		{"two to -inf", 2, math.Inf(-1), 0},
	}
	for _, c := range cases {
		if got := JsPow(c.x, c.y); !sameFloat(got, c.want) {
			t.Errorf("%s: JsPow(%v, %v) = %v, want %v", c.name, c.x, c.y, got, c.want)
		}
	}
}

func TestFastIndex(t *testing.T) {
	cases := []struct {
		x    float64
		want int
		ok   bool
	}{
		{0, 0, true},
		{negZero, 0, true},
		{42, 42, true},
		{2147483647, 2147483647, true},
		{2147483648, 0, false},
		{-1, 0, false},
		{1.5, 0, false},
		{math.NaN(), 0, false},
		{math.Inf(1), 0, false},
	}
	for _, c := range cases {
		got, ok := FastIndex(c.x)
		if got != c.want || ok != c.ok {
			t.Errorf("FastIndex(%v) = (%d, %v), want (%d, %v)", c.x, got, ok, c.want, c.ok)
		}
	}
}

func TestToInt32AndToUint32(t *testing.T) {
	cases := []struct {
		x   float64
		i32 int32
		u32 uint32
	}{
		{0, 0, 0},
		{negZero, 0, 0},
		{math.NaN(), 0, 0},
		{math.Inf(1), 0, 0},
		{math.Inf(-1), 0, 0},
		{1.9, 1, 1},
		{-1.9, -1, 4294967295},
		{2147483648, -2147483648, 2147483648},
		{4294967296, 0, 0},
		{4294967297, 1, 1},
		{-4294967297, -1, 4294967295},
		{1e20, int32(uint32(math.Mod(1e20, 4294967296))), uint32(math.Mod(1e20, 4294967296))},
	}
	for _, c := range cases {
		if got := ToInt32(c.x); got != c.i32 {
			t.Errorf("ToInt32(%v) = %d, want %d", c.x, got, c.i32)
		}
		if got := ToUint32(c.x); got != c.u32 {
			t.Errorf("ToUint32(%v) = %d, want %d", c.x, got, c.u32)
		}
	}
}

func TestToInteger(t *testing.T) {
	cases := []struct{ x, want float64 }{
		{math.NaN(), 0},
		{negZero, 0},
		{-0.5, 0},
		{2.7, 2},
		{-2.7, -2},
		{math.Inf(1), math.Inf(1)},
		{math.Inf(-1), math.Inf(-1)},
	}
	for _, c := range cases {
		if got := ToInteger(c.x); !sameFloat(got, c.want) {
			t.Errorf("ToInteger(%v) = %v, want %v", c.x, got, c.want)
		}
	}
}

func TestFormatNumberAndNumToString(t *testing.T) {
	cases := []struct {
		x    float64
		want string
	}{
		{math.NaN(), "NaN"},
		{0, "0"},
		{negZero, "0"},
		{math.Inf(1), "Infinity"},
		{math.Inf(-1), "-Infinity"},
		{1, "1"},
		{-42, "-42"},
		{1.5, "1.5"},
		{-0.25, "-0.25"},
		{123456789, "123456789"},
		{1e20, "100000000000000000000"},
		{1e21, "1e+21"},
		{1.5e21, "1.5e+21"},
		{0.000001, "0.000001"},
		{0.0000001, "1e-7"},
		{1.25e-7, "1.25e-7"},
		{-1.25e-7, "-1.25e-7"},
		{123.456, "123.456"},
		{5e-324, "5e-324"},
		{1.7976931348623157e308, "1.7976931348623157e+308"},
	}
	for _, c := range cases {
		if got := FormatNumber(c.x); got != c.want {
			t.Errorf("FormatNumber(%v) = %q, want %q", c.x, got, c.want)
		}
		if got := NumToString(c.x); got != c.want {
			t.Errorf("NumToString(%v) = %q, want %q", c.x, got, c.want)
		}
	}
}

func TestParseFloatPrefix(t *testing.T) {
	cases := []struct {
		s    string
		want float64
	}{
		{"3.14abc", 3.14},
		{"  \t\n42", 42},
		{"\u00a0\ufeff7", 7},
		{"-0", negZero},
		{"+5", 5},
		{".5", 0.5},
		{"5.", 5},
		{"1e3", 1000},
		{"1e", 1},
		{"1e+", 1},
		{"2E-2x", 0.02},
		{"Infinity", math.Inf(1)},
		{"-Infinityx", math.Inf(-1)},
		{"+Infinity", math.Inf(1)},
		{"1e400", math.Inf(1)},
		{"", math.NaN()},
		{".", math.NaN()},
		{"-", math.NaN()},
		{"abc", math.NaN()},
		{"0x10", 0},
	}
	for _, c := range cases {
		if got := ParseFloatPrefix(c.s); !sameFloat(got, c.want) {
			t.Errorf("ParseFloatPrefix(%q) = %v, want %v", c.s, got, c.want)
		}
	}
}

func TestParseJSNumber(t *testing.T) {
	cases := []struct {
		s    string
		want float64
	}{
		{"", 0},
		{"   ", 0},
		{" 12 ", 12},
		{"\ufeff1", 1},
		{"\u20281\u2029", 1},
		{"\u00851", math.NaN()},
		{"Infinity", math.Inf(1)},
		{"+Infinity", math.Inf(1)},
		{"-Infinity", math.Inf(-1)},
		{"infinity", math.NaN()},
		{"inf", math.NaN()},
		{"nan", math.NaN()},
		{"0x1F", 31},
		{"0XfF", 255},
		{"0o17", 15},
		{"0b101", 5},
		{"0b102", math.NaN()},
		{"0xg", math.NaN()},
		{"0x", math.NaN()},
		{"-0x10", math.NaN()},
		{"1_000", math.NaN()},
		{"1e3", 1000},
		{"-2.5", -2.5},
		{"1e", math.NaN()},
		{".", math.NaN()},
		{"1e999", math.Inf(1)},
		{"12px", math.NaN()},
	}
	for _, c := range cases {
		if got := parseJSNumber(c.s); !sameFloat(got, c.want) {
			t.Errorf("parseJSNumber(%q) = %v, want %v", c.s, got, c.want)
		}
	}
}

func TestQuoteString(t *testing.T) {
	// Strings quote as psychoscript's convert::quote does: double quotes,
	// JSON's escapes, and other control characters as \u escapes.
	got := QuoteString("a'b\"\\c\n\r\t\b\f\x01dé")
	want := `"a'b\"\\c\n\r\t\b\f\u0001dé"`
	if got != want {
		t.Fatalf("QuoteString = %q, want %q", got, want)
	}
	if QuoteString("") != `""` {
		t.Fatal(`empty string must quote as ""`)
	}

	// Quoted text is still VM text: a lone surrogate is escaped, and a
	// literal mark stays doubled whether or not a surrogate is beside it.
	mark := string(LoneSurrogateMark)
	if got, want := QuoteString(StringFromUnits([]uint16{0xdbff, 0xdfff, 'a', 0xd800})), `"`+mark+mark+`a\ud800"`; got != want {
		t.Fatalf("QuoteString of a mark = %q, want %q", got, want)
	}
}

func TestIsJSWhitespace(t *testing.T) {
	yes := []rune{'\t', '\n', '\v', '\f', '\r', ' ', '\u00a0', '\u1680', '\u2000', '\u2005', '\u200a',
		'\u2028', '\u2029', '\u202f', '\u205f', '\u3000', '\ufeff'}
	for _, r := range yes {
		if !IsJSWhitespace(r) {
			t.Errorf("IsJSWhitespace(%U) = false, want true", r)
		}
	}
	no := []rune{'a', '0', '\u0085', '\u200b', '\u180e', 0}
	for _, r := range no {
		if IsJSWhitespace(r) {
			t.Errorf("IsJSWhitespace(%U) = true, want false", r)
		}
	}
}

// TestTrimJSSpace checks that the ASCII first trims match strings.TrimFunc
// with IsJSWhitespace, including non ASCII edges and invalid UTF-8.
func TestTrimJSSpace(t *testing.T) {
	// Compare each trim against the rune scan on mixed edges.
	cases := []string{"", " ", " \t\n\v\f\r", "5", " 5 ", "\u00a05\u3000", " \ufeff 1.5\u2028 \t",
		"\u00855\u0085", "a b", " \xff1\xff ", "\t\u2003x\u2003\t", " "}
	for _, s := range cases {
		if got, want := TrimJSSpace(s), strings.TrimFunc(s, IsJSWhitespace); got != want {
			t.Errorf("TrimJSSpace(%q) = %q, want %q", s, got, want)
		}
		if got, want := TrimLeftJSSpace(s), strings.TrimLeftFunc(s, IsJSWhitespace); got != want {
			t.Errorf("TrimLeftJSSpace(%q) = %q, want %q", s, got, want)
		}
		if got, want := TrimRightJSSpace(s), strings.TrimRightFunc(s, IsJSWhitespace); got != want {
			t.Errorf("TrimRightJSSpace(%q) = %q, want %q", s, got, want)
		}
	}
}

func TestArithAndCompareHelpers(t *testing.T) {
	arith := []struct {
		op   ArithOp
		want Value
	}{
		{ArithAdd, NumValue(9)},
		{ArithSub, NumValue(3)},
		{ArithMul, NumValue(18)},
		{ArithDiv, NumValue(2)},
		{ArithMod, NumValue(0)},
		{ArithLt, BoolValue(false)},
		{ArithLe, BoolValue(false)},
		{ArithGt, BoolValue(true)},
		{ArithGe, BoolValue(true)},
		{ArithStrictEq, BoolValue(false)},
		{ArithStrictNe, BoolValue(true)},
		{ArithOp(99), UndefValue()},
	}
	for _, c := range arith {
		if got := arithNum(c.op, 6, 3); got != c.want {
			t.Errorf("arithNum(%d, 6, 3) = %+v, want %+v", c.op, got, c.want)
		}
	}
	cmp := []struct {
		op   ArithOp
		want bool
	}{
		{ArithLt, true}, {ArithLe, true}, {ArithGt, false}, {ArithGe, false},
		{ArithStrictEq, false}, {ArithStrictNe, true}, {ArithAdd, false},
	}
	for _, c := range cmp {
		if got := compareNum(c.op, 1, 2); got != c.want {
			t.Errorf("compareNum(%d, 1, 2) = %v, want %v", c.op, got, c.want)
		}
	}
	if !compareNum(ArithLe, 2, 2) || !compareNum(ArithGe, 2, 2) || !compareNum(ArithStrictEq, 2, 2) {
		t.Error("equal operands must satisfy <=, >= and ===")
	}
	if abs(-3) != 3 || abs(4) != 4 {
		t.Error("abs is wrong")
	}
	if digitValue('7') != 7 || digitValue('b') != 11 || digitValue('Z') != 35 || digitValue('!') != -1 {
		t.Error("digitValue is wrong")
	}
	if satAdd(math.MaxUint64-1, 5) != math.MaxUint64 || satAdd(2, 3) != 5 {
		t.Error("satAdd is wrong")
	}
}

func TestEvalNumericBinary(t *testing.T) {
	cases := []struct {
		code OpCode
		a, b float64
		want Value
	}{
		{OpSub, 5, 3, NumValue(2)},
		{OpMul, 5, 3, NumValue(15)},
		{OpDiv, 6, 3, NumValue(2)},
		{OpMod, 7, 3, NumValue(1)},
		{OpPow, 2, 3, NumValue(8)},
		{OpLt, 1, 2, BoolValue(true)},
		{OpLe, 2, 2, BoolValue(true)},
		{OpGt, 1, 2, BoolValue(false)},
		{OpGe, 1, 2, BoolValue(false)},
		{OpBitAnd, 6, 3, NumValue(2)},
		{OpBitOr, 6, 3, NumValue(7)},
		{OpBitXor, 6, 3, NumValue(5)},
		{OpShl, 1, 33, NumValue(2)},
		{OpShr, -8, 1, NumValue(-4)},
		{OpUShr, -1, 28, NumValue(15)},
		{OpUShr, -1, 0, NumValue(4294967295)},
	}
	for _, c := range cases {
		if got := evalNumericBinary(c.code, c.a, c.b); got != c.want {
			t.Errorf("evalNumericBinary(%d, %v, %v) = %+v, want %+v", c.code, c.a, c.b, got, c.want)
		}
	}
	if got := evalNumericBinary(OpNop, 1, 2); got.Kind != KindNum || !math.IsNaN(got.Num) {
		t.Errorf("unknown opcode must give NaN, got %+v", got)
	}
}

// TestRemFast checks the reciprocal remainder against the divide for edge
// dividends and divisors and a pseudo random sample of both.
func TestRemFast(t *testing.T) {
	ds := []uint32{2, 3, 7, 10, 1000003, 1<<16 + 1, 1<<31 - 1, 1 << 31, ^uint32(0)}
	ns := []uint32{0, 1, 2, 3, 1<<16 - 1, 1 << 16, 1<<31 - 1, 1 << 31, ^uint32(0) - 1, ^uint32(0)}
	x := uint64(0x9e3779b97f4a7c15)
	for range 4096 {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
		ns = append(ns, uint32(x))
		if d := uint32(x >> 32); d >= 2 {
			ds = append(ds, d, d>>16|2)
		}
	}
	for _, d := range ds {
		m := RemReciprocal(d)
		for _, n := range ns {
			if got, want := remFast(n, d, m), n%d; got != want {
				t.Fatalf("remFast(%d, %d) = %d, want %d", n, d, got, want)
			}
			for _, k := range []uint32{d - 1, d, d + 1, 2*d - 1} {
				if got, want := remFast(k, d, m), k%d; got != want {
					t.Fatalf("remFast(%d, %d) = %d, want %d", k, d, got, want)
				}
			}
		}
	}
}

// TestAppendShortFraction checks the short fraction path against strconv's
// shortest digits on decimals of every scale it tries and past them, their
// neighbouring floats, and random bit patterns: whenever it answers, its text
// must be the shortest plain decimal that reads back as x.
func TestAppendShortFraction(t *testing.T) {
	// Gather decimals m/10^k, their neighbours, and random finite floats.
	rng := rand.New(rand.NewPCG(1, 2))
	var xs []float64
	for range 200000 {
		m := float64(rng.Int64N(1_000_000_000_000_000)) / math.Pow(10, float64(rng.IntN(16)))
		k := rng.IntN(9)
		x := math.Trunc(m) / math.Pow(10, float64(k))
		xs = append(xs, x, -x, math.Nextafter(x, 0), math.Nextafter(x, math.Inf(1)))
		if f := math.Float64frombits(rng.Uint64()); !math.IsNaN(f) && !math.IsInf(f, 0) {
			xs = append(xs, f)
		}
	}
	xs = append(xs, 0.5, 0.1, 0.3, 0.1+0.2, 1e-6, 1.5e-6, 1e-7, 123456789012345.6, 999999999999999.9, 0.000001, 4.35)

	// Every answer matches strconv's shortest plain form.
	hits := 0
	for _, x := range xs {
		if x == 0 || x == math.Trunc(x) {
			continue
		}
		out, ok := appendShortFraction(nil, x)
		if !ok {
			continue
		}
		hits++
		if want := strconv.FormatFloat(x, 'f', -1, 64); string(out) != want {
			t.Fatalf("appendShortFraction(%v) = %q, want %q", x, out, want)
		}
	}
	if hits < 100000 {
		t.Fatalf("only %d inputs took the short path", hits)
	}
}

// TestExactDecimalMatchesParseFloat checks that ExactDecimal agrees with
// strconv.ParseFloat, the sign of zero included, on random signed decimal
// text of up to 16 characters, and declines text outside its form.
func TestExactDecimalMatchesParseFloat(t *testing.T) {
	// Accepted forms must round as ParseFloat does.
	rng := rand.New(rand.NewPCG(3, 4))
	const chars = "0123456789."
	for range 200000 {
		b := []byte{"+-0"[rng.IntN(3)]}
		for range 1 + rng.IntN(16) {
			b = append(b, chars[rng.IntN(len(chars))])
		}
		s := string(b)
		if s[0] == '0' {
			s = s[1:]
		}
		got, ok := ExactDecimal(s)
		if !ok {
			continue
		}
		want, err := strconv.ParseFloat(s, 64)
		if err != nil || !sameFloat(got, want) {
			t.Fatalf("ExactDecimal(%q) = %v, ParseFloat %v, %v", s, got, want, err)
		}
	}

	// Other text is declined.
	for _, s := range []string{"", "+", "-", ".", "-.", "1.2.3", "1e3", " 1", "1 ", "0x1", "1234567890123456", "Infinity"} {
		if _, ok := ExactDecimal(s); ok {
			t.Fatalf("ExactDecimal(%q) accepted", s)
		}
	}
}
