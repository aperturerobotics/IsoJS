package date

import (
	"errors"
	"math"
	"strings"
	"testing"
)

// ---------- helpers ----------

// nlStr, nlNum, nlBool, nlBig, nlSym, nlObj, and nlNull build option values.
func nlStr(s string) *Prim  { return &Prim{Kind: PrimStr, Str: s} }
func nlNum(n float64) *Prim { return &Prim{Kind: PrimNum, Num: n} }
func nlBool(b bool) *Prim   { return &Prim{Kind: PrimBool, Bool: b} }
func nlBig(s string) *Prim  { return &Prim{Kind: PrimBig, Str: s} }
func nlSym() *Prim          { return &Prim{Kind: PrimSym} }
func nlObj(s string) *Prim  { return &Prim{Kind: PrimObj, Str: s} }
func nlNull() *Prim         { return &Prim{Kind: PrimNull} }

// nlRequest builds a NumberLocaleRequest whose options are taken from opts by name.
func nlRequest(t *testing.T, opts map[string]*Prim) *NumberLocaleRequest {
	t.Helper()
	req := &NumberLocaleRequest{Method: "Number.prototype.toLocaleString", Options: make([]*Prim, len(NumberOptionsNames))}
	for name, val := range opts {
		idx := -1
		for i, n := range NumberOptionsNames {
			if n == name {
				idx = i
			}
		}
		if idx < 0 {
			t.Fatalf("unknown option %q", name)
		}
		req.Options[idx] = val
	}
	return req
}

// nlDefaults returns the options ResolveNumberOptions produces when no option is given.
func nlDefaults() NumberOptions {
	return NumberOptions{
		MinimumIntegerDigits:     1,
		MinimumFractionDigits:    0,
		MaximumFractionDigits:    3,
		MinimumSignificantDigits: 1,
		MaximumSignificantDigits: 21,
		RoundingType:             RoundingTypeFractionDigits,
		RoundingIncrement:        1,
		RoundingMode:             RoundingHalfExpand,
		UseGrouping:              GroupingAuto,
		SignDisplay:              SignDisplayAuto,
	}
}

// nlFormat formats input with options derived from the defaults by mutate.
func nlFormat(t *testing.T, input Numeric, tags []string, mutate func(*NumberOptions)) string {
	t.Helper()
	opts := nlDefaults()
	if mutate != nil {
		mutate(&opts)
	}
	got, err := FormatNumber(input, tags, &opts)
	if err != nil {
		t.Fatalf("FormatNumber(%+v, %v) error: %v", input, tags, err)
	}
	return got
}

func nlFrac(minFrac, maxFrac uint8) func(*NumberOptions) {
	return func(o *NumberOptions) { o.MinimumFractionDigits, o.MaximumFractionDigits = minFrac, maxFrac }
}

// ---------- constructors and fallback ----------

func TestNumericConstructors(t *testing.T) {
	n := NumericNumber(-1.5)
	if n.IsBigInt || n.Num != -1.5 || n.BigDigits != "" {
		t.Fatalf("NumericNumber(-1.5) = %+v", n)
	}
	b := NumericBigInt("-123")
	if !b.IsBigInt || b.BigDigits != "-123" || b.Num != 0 {
		t.Fatalf("NumericBigInt(-123) = %+v", b)
	}
}

func TestFallbackNumber(t *testing.T) {
	cases := []struct {
		in   Numeric
		want string
	}{
		{NumericNumber(1234.5), "1234.5"},
		{NumericNumber(-0.0), "0"},
		{NumericNumber(math.NaN()), "NaN"},
		{NumericNumber(math.Inf(1)), "Infinity"},
		{NumericNumber(math.Inf(-1)), "-Infinity"},
		{NumericNumber(1e21), "1e+21"},
		{NumericNumber(1.5e-7), "1.5e-7"},
		{NumericBigInt("123456789012345678901234567890"), "123456789012345678901234567890"},
		{NumericBigInt("-42"), "-42"},
	}
	for _, tc := range cases {
		if got := FallbackNumber(tc.in); got != tc.want {
			t.Errorf("FallbackNumber(%+v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// ---------- Prim conversions ----------

func TestPrimText(t *testing.T) {
	cases := []struct {
		name string
		p    Prim
		want string
	}{
		{"null", Prim{Kind: PrimNull}, "null"},
		{"true", Prim{Kind: PrimBool, Bool: true}, "true"},
		{"false", Prim{Kind: PrimBool}, "false"},
		{"int", Prim{Kind: PrimNum, Num: 42}, "42"},
		{"fraction", Prim{Kind: PrimNum, Num: -1.5}, "-1.5"},
		{"NaN", Prim{Kind: PrimNum, Num: math.NaN()}, "NaN"},
		{"+Inf", Prim{Kind: PrimNum, Num: math.Inf(1)}, "Infinity"},
		{"-Inf", Prim{Kind: PrimNum, Num: math.Inf(-1)}, "-Infinity"},
		{"-0", Prim{Kind: PrimNum, Num: math.Copysign(0, -1)}, "0"},
		{"large", Prim{Kind: PrimNum, Num: 1e21}, "1e+21"},
		{"small", Prim{Kind: PrimNum, Num: 1e-7}, "1e-7"},
		{"string", Prim{Kind: PrimStr, Str: "abc"}, "abc"},
		{"empty string", Prim{Kind: PrimStr}, ""},
		{"bigint", Prim{Kind: PrimBig, Str: "-12"}, "-12"},
		{"object", Prim{Kind: PrimObj, Str: "[object Object]"}, "[object Object]"},
	}
	for _, tc := range cases {
		got, err := tc.p.Text()
		if err != nil || got != tc.want {
			t.Errorf("%s: Text() = (%q, %v), want %q", tc.name, got, err, tc.want)
		}
	}
	if _, err := (Prim{Kind: PrimSym}).Text(); err == nil || err.Kind != LocaleTypeError ||
		err.Message != "Cannot convert a symbol to a string" {
		t.Errorf("symbol Text() err = %v", err)
	}
}

func TestPrimNumber(t *testing.T) {
	cases := []struct {
		name string
		p    Prim
		want float64
	}{
		{"null", Prim{Kind: PrimNull}, 0},
		{"true", Prim{Kind: PrimBool, Bool: true}, 1},
		{"false", Prim{Kind: PrimBool}, 0},
		{"num", Prim{Kind: PrimNum, Num: 2.5}, 2.5},
		{"NaN", Prim{Kind: PrimNum, Num: math.NaN()}, math.NaN()},
		{"string", Prim{Kind: PrimStr, Str: " 42 "}, 42},
		{"empty string", Prim{Kind: PrimStr}, 0},
		{"bad string", Prim{Kind: PrimStr, Str: "4x"}, math.NaN()},
		{"object", Prim{Kind: PrimObj, Str: "0x1F"}, 31},
		{"opaque object", Prim{Kind: PrimObj, Str: "[object Object]"}, math.NaN()},
	}
	for _, tc := range cases {
		got, err := tc.p.Number()
		if err != nil || !sameNumber(got, tc.want) {
			t.Errorf("%s: Number() = (%v, %v), want %v", tc.name, got, err, tc.want)
		}
	}
	errCases := []struct {
		p    Prim
		want string
	}{
		{Prim{Kind: PrimBig, Str: "1"}, "Conversion from 'BigInt' to 'number' is not allowed."},
		{Prim{Kind: PrimSym}, "Cannot convert a symbol to a number"},
	}
	for _, tc := range errCases {
		if _, err := tc.p.Number(); err == nil || err.Kind != LocaleTypeError || err.Message != tc.want {
			t.Errorf("Number() of kind %d err = %v, want TypeError %q", tc.p.Kind, err, tc.want)
		}
	}
}

func TestPrimTruthy(t *testing.T) {
	cases := []struct {
		name string
		p    Prim
		want bool
	}{
		{"null", Prim{Kind: PrimNull}, false},
		{"true", Prim{Kind: PrimBool, Bool: true}, true},
		{"false", Prim{Kind: PrimBool}, false},
		{"zero", Prim{Kind: PrimNum}, false},
		{"-0", Prim{Kind: PrimNum, Num: math.Copysign(0, -1)}, false},
		{"NaN", Prim{Kind: PrimNum, Num: math.NaN()}, false},
		{"one", Prim{Kind: PrimNum, Num: 1}, true},
		{"-Inf", Prim{Kind: PrimNum, Num: math.Inf(-1)}, true},
		{"empty string", Prim{Kind: PrimStr}, false},
		{"string 0", Prim{Kind: PrimStr, Str: "0"}, true},
		{"string false", Prim{Kind: PrimStr, Str: "false"}, true},
		{"bigint 0", Prim{Kind: PrimBig, Str: "0"}, false},
		{"bigint -0", Prim{Kind: PrimBig, Str: "-0"}, false},
		{"bigint 1", Prim{Kind: PrimBig, Str: "1"}, true},
		{"symbol", Prim{Kind: PrimSym}, true},
		{"object", Prim{Kind: PrimObj}, true},
	}
	for _, tc := range cases {
		if got := tc.p.Truthy(); got != tc.want {
			t.Errorf("%s: Truthy() = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// ---------- number/string conversion ----------

func TestNumToString(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0, "0"},
		{math.Copysign(0, -1), "0"},
		{math.NaN(), "NaN"},
		{math.Inf(1), "Infinity"},
		{math.Inf(-1), "-Infinity"},
		{1, "1"},
		{-1.5, "-1.5"},
		{0.1, "0.1"},
		{123.456, "123.456"},
		{1e20, "100000000000000000000"},
		{123456789012345680000, "123456789012345680000"},
		{1e21, "1e+21"},
		{-1e21, "-1e+21"},
		{1.5e300, "1.5e+300"},
		{math.MaxFloat64, "1.7976931348623157e+308"},
		{1e-6, "0.000001"},
		{1e-7, "1e-7"},
		{-1.5e-7, "-1.5e-7"},
		{1.23e-18, "1.23e-18"},
		{5e-324, "5e-324"},
	}
	for _, tc := range cases {
		if got := NumToString(tc.in); got != tc.want {
			t.Errorf("NumToString(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestStrToNum(t *testing.T) {
	cases := []struct {
		in   string
		want float64
	}{
		// Empty and whitespace.
		{"", 0},
		{"   ", 0},
		{" \t\n\v\f\r12\u00a0", 12},
		{"\ufeff7\u3000", 7},
		{"\u2005 3 \u200a", 3},
		{"\u1680\u2028\u2029\u202f\u205f9", 9},
		{"\u180e1", math.NaN()},
		// Radix prefixes.
		{"0x1A", 26},
		{"0X1a", 26},
		{"0o17", 15},
		{"0O7", 7},
		{"0b101", 5},
		{"0B1", 1},
		{"0x1fffffffffffff", 9007199254740991},
		{"0x" + strings.Repeat("F", 300), math.Inf(1)},
		{"0x", math.NaN()},
		{"0b", math.NaN()},
		{"0xG", math.NaN()},
		{"0b2", math.NaN()},
		{"0o8", math.NaN()},
		{"0x_1", math.NaN()},
		{"0x1_0", math.NaN()},
		{"0x-1", math.NaN()},
		{"0x+1", math.NaN()},
		{"-0x10", math.NaN()},
		{"+0x10", math.NaN()},
		{"00012", 12},
		// Infinity.
		{"Infinity", math.Inf(1)},
		{"+Infinity", math.Inf(1)},
		{"-Infinity", math.Inf(-1)},
		{"  -Infinity  ", math.Inf(-1)},
		{"infinity", math.NaN()},
		{"INFINITY", math.NaN()},
		{"Inf", math.NaN()},
		{"NaN", math.NaN()},
		// Decimal literals.
		{"42", 42},
		{"+5", 5},
		{"-0", math.Copysign(0, -1)},
		{"1e3", 1000},
		{"1E-3", 0.001},
		{"1e+3", 1000},
		{".5", 0.5},
		{"5.", 5},
		{"-.5", -0.5},
		{"1.25e2", 125},
		{"1e400", math.Inf(1)},
		{"-1e400", math.Inf(-1)},
		{"1e-400", 0},
		// Invalid literals.
		{"1e", math.NaN()},
		{"1e+", math.NaN()},
		{"e5", math.NaN()},
		{".", math.NaN()},
		{"-", math.NaN()},
		{"+", math.NaN()},
		{".e1", math.NaN()},
		{"1.2.3", math.NaN()},
		{"12abc", math.NaN()},
		{"1_000", math.NaN()},
		{"1 2", math.NaN()},
		{"--1", math.NaN()},
		{"0x10.5", math.NaN()},
	}
	for _, tc := range cases {
		if got := StrToNum(tc.in); !sameNumber(got, tc.want) {
			t.Errorf("StrToNum(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

// ---------- option table ----------

func TestIsNumericOption(t *testing.T) {
	if len(NumberOptionsNames) != 21 {
		t.Fatalf("len(NumberOptionsNames) = %d, want 21", len(NumberOptionsNames))
	}
	numeric := map[string]bool{
		"minimumIntegerDigits":     true,
		"minimumFractionDigits":    true,
		"maximumFractionDigits":    true,
		"minimumSignificantDigits": true,
		"maximumSignificantDigits": true,
		"roundingIncrement":        true,
	}
	for i, name := range NumberOptionsNames {
		if got := IsNumericOption(i); got != numeric[name] {
			t.Errorf("IsNumericOption(%d /* %s */) = %v, want %v", i, name, got, numeric[name])
		}
	}
	for _, i := range []int{-1, 21, 100} {
		if IsNumericOption(i) {
			t.Errorf("IsNumericOption(%d) = true, want false", i)
		}
	}
}

// ---------- ResolveNumberOptions ----------

func TestResolveNumberOptionsDefaults(t *testing.T) {
	for name, req := range map[string]*NumberLocaleRequest{
		"no options slice": {Method: "m"},
		"all absent":       nlRequest(t, nil),
	} {
		got, err := ResolveNumberOptions(req)
		if err != nil {
			t.Fatalf("%s: unexpected error %v", name, err)
		}
		if got != nlDefaults() {
			t.Errorf("%s: got %+v, want %+v", name, got, nlDefaults())
		}
	}
}

func TestResolveNumberOptionsErrors(t *testing.T) {
	const method = "Number.prototype.toLocaleString"
	cases := []struct {
		name string
		opts map[string]*Prim
		kind LocaleErrorKind
		msg  string
	}{
		{"localeMatcher", map[string]*Prim{"localeMatcher": nlStr("x")}, LocaleRangeError,
			"localeMatcher must be either \"lookup\" or \"best fit\""},
		{"localeMatcher symbol", map[string]*Prim{"localeMatcher": nlSym()}, LocaleTypeError,
			"Cannot convert a symbol to a string"},
		{"numberingSystem short", map[string]*Prim{"numberingSystem": nlStr("ab")}, LocaleRangeError,
			"numberingSystem is not a well-formed numbering system value"},
		{"numberingSystem long", map[string]*Prim{"numberingSystem": nlStr("abcdefghi")}, LocaleRangeError,
			"numberingSystem is not a well-formed"},
		{"numberingSystem bad subtag", map[string]*Prim{"numberingSystem": nlStr("latn-x")}, LocaleRangeError,
			"numberingSystem is not a well-formed"},
		{"numberingSystem punctuation", map[string]*Prim{"numberingSystem": nlStr("ab!c")}, LocaleRangeError,
			"numberingSystem is not a well-formed"},
		{"numberingSystem empty", map[string]*Prim{"numberingSystem": nlStr("")}, LocaleRangeError,
			"numberingSystem is not a well-formed"},
		{"numberingSystem symbol", map[string]*Prim{"numberingSystem": nlSym()}, LocaleTypeError,
			"Cannot convert a symbol to a string"},
		{"style", map[string]*Prim{"style": nlStr("bogus")}, LocaleRangeError,
			"style must be either \"decimal\", \"percent\", \"currency\", or \"unit\""},
		{"currency short", map[string]*Prim{"currency": nlStr("US")}, LocaleRangeError,
			"currency is not a well-formed currency code"},
		{"currency digits", map[string]*Prim{"currency": nlStr("U5D")}, LocaleRangeError,
			"currency is not a well-formed currency code"},
		{"currency symbol", map[string]*Prim{"currency": nlSym()}, LocaleTypeError, "symbol"},
		{"currencyDisplay", map[string]*Prim{"currencyDisplay": nlStr("x")}, LocaleRangeError,
			"currencyDisplay must be either \"code\", \"symbol\", or \"name\""},
		{"currencySign", map[string]*Prim{"currencySign": nlStr("x")}, LocaleRangeError,
			"currencySign must be either \"standard\" or \"accounting\""},
		{"unit", map[string]*Prim{"unit": nlStr("furlong")}, LocaleRangeError,
			"unit is not a well-formed unit identifier"},
		{"unit bad denominator", map[string]*Prim{"unit": nlStr("meter-per-furlong")}, LocaleRangeError,
			"unit is not a well-formed unit identifier"},
		{"unit bad numerator", map[string]*Prim{"unit": nlStr("furlong-per-hour")}, LocaleRangeError,
			"unit is not a well-formed unit identifier"},
		{"unit dangling per", map[string]*Prim{"unit": nlStr("meter-per")}, LocaleRangeError,
			"unit is not a well-formed unit identifier"},
		{"unit symbol", map[string]*Prim{"unit": nlSym()}, LocaleTypeError, "symbol"},
		{"unitDisplay", map[string]*Prim{"unitDisplay": nlStr("x")}, LocaleRangeError,
			"unitDisplay must be either \"short\", \"narrow\", or \"long\""},
		{"currency style without currency", map[string]*Prim{"style": nlStr("currency")}, LocaleTypeError,
			"currency must be a string"},
		{"unit style without unit", map[string]*Prim{"style": nlStr("unit")}, LocaleTypeError,
			"unit must be a string"},
		{"notation", map[string]*Prim{"notation": nlStr("x")}, LocaleRangeError,
			"notation must be either \"standard\", \"scientific\", \"engineering\", or \"compact\""},
		{"minimumIntegerDigits zero", map[string]*Prim{"minimumIntegerDigits": nlNum(0)}, LocaleRangeError,
			"minimumIntegerDigits is out of range"},
		{"minimumIntegerDigits 22", map[string]*Prim{"minimumIntegerDigits": nlNum(22)}, LocaleRangeError,
			"minimumIntegerDigits is out of range"},
		{"minimumIntegerDigits NaN", map[string]*Prim{"minimumIntegerDigits": nlStr("abc")}, LocaleRangeError,
			"minimumIntegerDigits is out of range"},
		{"minimumIntegerDigits null", map[string]*Prim{"minimumIntegerDigits": nlNull()}, LocaleRangeError,
			"minimumIntegerDigits is out of range"},
		{"minimumIntegerDigits bigint", map[string]*Prim{"minimumIntegerDigits": nlBig("2")}, LocaleTypeError,
			"Conversion from 'BigInt' to 'number' is not allowed."},
		{"minimumIntegerDigits symbol", map[string]*Prim{"minimumIntegerDigits": nlSym()}, LocaleTypeError,
			"Cannot convert a symbol to a number"},
		{"roundingIncrement zero", map[string]*Prim{"roundingIncrement": nlNum(0)}, LocaleRangeError,
			"roundingIncrement is out of range"},
		{"roundingIncrement 5001", map[string]*Prim{"roundingIncrement": nlNum(5001)}, LocaleRangeError,
			"roundingIncrement is out of range"},
		{"roundingIncrement 3", map[string]*Prim{"roundingIncrement": nlNum(3)}, LocaleRangeError,
			"roundingIncrement must be one of 1, 2, 5, 10, 20, 25, 50, 100, 200, 250, 500, 1000, 2000, 2500, 5000"},
		{"roundingIncrement 30", map[string]*Prim{"roundingIncrement": nlNum(30)}, LocaleRangeError,
			"roundingIncrement must be one of"},
		{"roundingIncrement bigint", map[string]*Prim{"roundingIncrement": nlBig("5")}, LocaleTypeError,
			"Conversion from 'BigInt'"},
		{"roundingMode", map[string]*Prim{"roundingMode": nlStr("up")}, LocaleRangeError,
			"roundingMode must be either \"ceil\", \"floor\", \"expand\", \"trunc\", \"halfCeil\", \"halfFloor\", \"halfExpand\", \"halfTrunc\", or \"halfEven\""},
		{"roundingPriority", map[string]*Prim{"roundingPriority": nlStr("x")}, LocaleRangeError,
			"roundingPriority must be either \"auto\", \"morePrecision\", or \"lessPrecision\""},
		{"trailingZeroDisplay", map[string]*Prim{"trailingZeroDisplay": nlStr("x")}, LocaleRangeError,
			"trailingZeroDisplay must be either \"auto\" or \"stripIfInteger\""},
		{"minimumSignificantDigits zero", map[string]*Prim{"minimumSignificantDigits": nlNum(0)}, LocaleRangeError,
			"minimumSignificantDigits is out of range"},
		{"minimumSignificantDigits bigint", map[string]*Prim{"minimumSignificantDigits": nlBig("1")}, LocaleTypeError,
			"Conversion from 'BigInt'"},
		{"maximumSignificantDigits 22", map[string]*Prim{"maximumSignificantDigits": nlNum(22)}, LocaleRangeError,
			"maximumSignificantDigits is out of range"},
		{"maximumSignificantDigits below minimum",
			map[string]*Prim{"minimumSignificantDigits": nlNum(5), "maximumSignificantDigits": nlNum(3)},
			LocaleRangeError, "maximumSignificantDigits is out of range"},
		{"maximumSignificantDigits symbol", map[string]*Prim{"maximumSignificantDigits": nlSym()}, LocaleTypeError,
			"Cannot convert a symbol to a number"},
		{"minimumFractionDigits 101", map[string]*Prim{"minimumFractionDigits": nlNum(101)}, LocaleRangeError,
			"minimumFractionDigits is out of range"},
		{"maximumFractionDigits negative", map[string]*Prim{"maximumFractionDigits": nlNum(-1)}, LocaleRangeError,
			"maximumFractionDigits is out of range"},
		{"maximumFractionDigits bigint", map[string]*Prim{"maximumFractionDigits": nlBig("2")}, LocaleTypeError,
			"Conversion from 'BigInt'"},
		{"fraction min above max",
			map[string]*Prim{"minimumFractionDigits": nlNum(5), "maximumFractionDigits": nlNum(2)},
			LocaleRangeError, "Computed minimumFractionDigits is larger than maximumFractionDigits"},
		{"fraction checked under morePrecision",
			map[string]*Prim{"roundingPriority": nlStr("morePrecision"), "maximumSignificantDigits": nlNum(2),
				"maximumFractionDigits": nlNum(200)},
			LocaleRangeError, "maximumFractionDigits is out of range"},
		{"increment with significant digits",
			map[string]*Prim{"roundingIncrement": nlNum(5), "maximumSignificantDigits": nlNum(2)},
			LocaleTypeError, "rounding type is not fraction-digits while roundingIncrement is specified"},
		{"increment with morePrecision",
			map[string]*Prim{"roundingIncrement": nlNum(5), "roundingPriority": nlStr("morePrecision")},
			LocaleTypeError, "rounding type is not fraction-digits while roundingIncrement is specified"},
		{"increment with lessPrecision",
			map[string]*Prim{"roundingIncrement": nlNum(10), "roundingPriority": nlStr("lessPrecision")},
			LocaleTypeError, "rounding type is not fraction-digits"},
		{"increment with differing fraction digits",
			map[string]*Prim{"roundingIncrement": nlNum(5), "minimumFractionDigits": nlNum(0), "maximumFractionDigits": nlNum(2)},
			LocaleRangeError,
			"maximumFractionDigits and minimumFractionDigits are different while roundingIncrement is specified"},
		{"increment with only maximumFractionDigits",
			map[string]*Prim{"roundingIncrement": nlNum(25), "maximumFractionDigits": nlNum(2)},
			LocaleRangeError, "are different while roundingIncrement is specified"},
		{"compactDisplay", map[string]*Prim{"compactDisplay": nlStr("x")}, LocaleRangeError,
			"compactDisplay must be either \"short\" or \"long\""},
		{"useGrouping string", map[string]*Prim{"useGrouping": nlStr("never")}, LocaleRangeError,
			"useGrouping must be either true, false, \"min2\", \"auto\", or \"always\""},
		{"useGrouping number", map[string]*Prim{"useGrouping": nlNum(1)}, LocaleRangeError,
			"useGrouping must be either"},
		{"useGrouping object", map[string]*Prim{"useGrouping": nlObj("[object Object]")}, LocaleRangeError,
			"useGrouping must be either"},
		{"useGrouping bigint", map[string]*Prim{"useGrouping": nlBig("1")}, LocaleRangeError,
			"useGrouping must be either"},
		{"useGrouping symbol", map[string]*Prim{"useGrouping": nlSym()}, LocaleTypeError,
			"Cannot convert a symbol to a string"},
		{"signDisplay", map[string]*Prim{"signDisplay": nlStr("x")}, LocaleRangeError,
			"signDisplay must be either \"auto\", \"never\", \"always\", \"exceptZero\", or \"negative\""},
		// Valid styles and notations that are not formatted are refused after every option validates.
		{"percent style refused", map[string]*Prim{"style": nlStr("percent")}, LocaleRangeError,
			method + ": style \"percent\" is not supported in the Rust implementation, only \"decimal\"; format the number yourself, e.g. with toFixed"},
		{"currency style refused", map[string]*Prim{"style": nlStr("currency"), "currency": nlStr("USD")}, LocaleRangeError,
			method + ": style \"currency\" is not supported"},
		{"unit style refused", map[string]*Prim{"style": nlStr("unit"), "unit": nlStr("kilometer-per-hour")},
			LocaleRangeError, method + ": style \"unit\" is not supported"},
		{"scientific refused", map[string]*Prim{"notation": nlStr("scientific")}, LocaleRangeError,
			method + ": notation \"scientific\" is not supported in the Rust implementation, only \"standard\""},
		{"engineering refused", map[string]*Prim{"notation": nlStr("engineering")}, LocaleRangeError,
			method + ": notation \"engineering\" is not supported"},
		{"compact refused", map[string]*Prim{"notation": nlStr("compact"), "compactDisplay": nlStr("long")},
			LocaleRangeError, method + ": notation \"compact\" is not supported"},
		{"style refused before notation",
			map[string]*Prim{"style": nlStr("percent"), "notation": nlStr("compact")},
			LocaleRangeError, "style \"percent\" is not supported"},
		{"validation precedes refusal",
			map[string]*Prim{"style": nlStr("percent"), "signDisplay": nlStr("x")},
			LocaleRangeError, "signDisplay must be either"},
		{"options read in order",
			map[string]*Prim{"localeMatcher": nlStr("x"), "style": nlStr("bogus")},
			LocaleRangeError, "localeMatcher must be"},
	}
	for _, tc := range cases {
		_, err := ResolveNumberOptions(nlRequest(t, tc.opts))
		if err == nil {
			t.Errorf("%s: expected error containing %q", tc.name, tc.msg)
			continue
		}
		if err.Kind != tc.kind || !strings.Contains(err.Message, tc.msg) {
			t.Errorf("%s: err = {kind %d, %q}, want kind %d containing %q", tc.name, err.Kind, err.Message, tc.kind, tc.msg)
		}
	}
}

func TestResolveNumberOptionsValues(t *testing.T) {
	cases := []struct {
		name string
		opts map[string]*Prim
		want func(*NumberOptions)
	}{
		{"localeMatcher lookup", map[string]*Prim{"localeMatcher": nlStr("lookup")}, nil},
		{"localeMatcher best fit", map[string]*Prim{"localeMatcher": nlStr("best fit")}, nil},
		{"numberingSystem", map[string]*Prim{"numberingSystem": nlStr("arab")},
			func(o *NumberOptions) { o.NumberingSystem = "arab" }},
		{"numberingSystem multi-subtag", map[string]*Prim{"numberingSystem": nlStr("abc-12345678")},
			func(o *NumberOptions) { o.NumberingSystem = "abc-12345678" }},
		{"numberingSystem object", map[string]*Prim{"numberingSystem": nlObj("deva")},
			func(o *NumberOptions) { o.NumberingSystem = "deva" }},
		{"style decimal", map[string]*Prim{"style": nlStr("decimal")}, nil},
		{"currency ignored for decimal", map[string]*Prim{"currency": nlStr("usd"), "currencyDisplay": nlStr("code"),
			"currencySign": nlStr("standard")}, nil},
		{"currencyDisplay symbol", map[string]*Prim{"currencyDisplay": nlStr("symbol"), "currencySign": nlStr("accounting")}, nil},
		{"currencyDisplay narrowSymbol", map[string]*Prim{"currencyDisplay": nlStr("narrowSymbol")}, nil},
		{"currencyDisplay name", map[string]*Prim{"currencyDisplay": nlStr("name")}, nil},
		{"simple unit", map[string]*Prim{"unit": nlStr("meter"), "unitDisplay": nlStr("short")}, nil},
		{"hyphenated unit", map[string]*Prim{"unit": nlStr("fluid-ounce"), "unitDisplay": nlStr("narrow")}, nil},
		{"compound unit", map[string]*Prim{"unit": nlStr("kilometer-per-hour"), "unitDisplay": nlStr("long")}, nil},
		{"compound hyphenated unit", map[string]*Prim{"unit": nlStr("mile-scandinavian-per-liter")}, nil},
		{"notation standard", map[string]*Prim{"notation": nlStr("standard")}, nil},
		{"minimumIntegerDigits floored", map[string]*Prim{"minimumIntegerDigits": nlNum(3.7)},
			func(o *NumberOptions) { o.MinimumIntegerDigits = 3 }},
		{"minimumIntegerDigits from string", map[string]*Prim{"minimumIntegerDigits": nlStr("21")},
			func(o *NumberOptions) { o.MinimumIntegerDigits = 21 }},
		{"minimumIntegerDigits from true", map[string]*Prim{"minimumIntegerDigits": nlBool(true)},
			func(o *NumberOptions) { o.MinimumIntegerDigits = 1 }},
		{"minimumFractionDigits only", map[string]*Prim{"minimumFractionDigits": nlNum(2)},
			func(o *NumberOptions) { o.MinimumFractionDigits, o.MaximumFractionDigits = 2, 3 }},
		{"minimumFractionDigits above default max", map[string]*Prim{"minimumFractionDigits": nlNum(5)},
			func(o *NumberOptions) { o.MinimumFractionDigits, o.MaximumFractionDigits = 5, 5 }},
		{"maximumFractionDigits only", map[string]*Prim{"maximumFractionDigits": nlNum(1)},
			func(o *NumberOptions) { o.MinimumFractionDigits, o.MaximumFractionDigits = 0, 1 }},
		{"maximumFractionDigits zero", map[string]*Prim{"maximumFractionDigits": nlNum(0)},
			func(o *NumberOptions) { o.MaximumFractionDigits = 0 }},
		{"maximumFractionDigits 100", map[string]*Prim{"maximumFractionDigits": nlNum(100)},
			func(o *NumberOptions) { o.MaximumFractionDigits = 100 }},
		{"both fraction digits", map[string]*Prim{"minimumFractionDigits": nlNum(1), "maximumFractionDigits": nlNum(4.9)},
			func(o *NumberOptions) { o.MinimumFractionDigits, o.MaximumFractionDigits = 1, 4 }},
		{"minimumSignificantDigits only", map[string]*Prim{"minimumSignificantDigits": nlNum(2)},
			func(o *NumberOptions) {
				o.MinimumSignificantDigits, o.RoundingType = 2, RoundingTypeSignificantDigits
			}},
		{"maximumSignificantDigits only", map[string]*Prim{"maximumSignificantDigits": nlNum(3)},
			func(o *NumberOptions) {
				o.MaximumSignificantDigits, o.RoundingType = 3, RoundingTypeSignificantDigits
			}},
		{"both significant digits", map[string]*Prim{"minimumSignificantDigits": nlNum(2), "maximumSignificantDigits": nlNum(2)},
			func(o *NumberOptions) {
				o.MinimumSignificantDigits, o.MaximumSignificantDigits = 2, 2
				o.RoundingType = RoundingTypeSignificantDigits
			}},
		{"fraction ignored when significant given",
			map[string]*Prim{"maximumSignificantDigits": nlNum(3), "maximumFractionDigits": nlNum(200)},
			func(o *NumberOptions) {
				o.MaximumSignificantDigits, o.RoundingType = 3, RoundingTypeSignificantDigits
			}},
		{"roundingPriority auto", map[string]*Prim{"roundingPriority": nlStr("auto")}, nil},
		{"morePrecision defaults", map[string]*Prim{"roundingPriority": nlStr("morePrecision")},
			func(o *NumberOptions) { o.RoundingType = RoundingTypeMorePrecision }},
		{"lessPrecision with digits",
			map[string]*Prim{"roundingPriority": nlStr("lessPrecision"), "maximumSignificantDigits": nlNum(2),
				"maximumFractionDigits": nlNum(1)},
			func(o *NumberOptions) {
				o.RoundingType = RoundingTypeLessPrecision
				o.MaximumSignificantDigits, o.MaximumFractionDigits = 2, 1
			}},
		{"increment with equal fraction digits",
			map[string]*Prim{"roundingIncrement": nlNum(25), "minimumFractionDigits": nlNum(2), "maximumFractionDigits": nlNum(2)},
			func(o *NumberOptions) {
				o.RoundingIncrement, o.MinimumFractionDigits, o.MaximumFractionDigits = 25, 2, 2
			}},
		{"increment with minimumFractionDigits only",
			map[string]*Prim{"roundingIncrement": nlNum(5), "minimumFractionDigits": nlNum(2)},
			func(o *NumberOptions) {
				o.RoundingIncrement, o.MinimumFractionDigits, o.MaximumFractionDigits = 5, 2, 2
			}},
		{"increment floored", map[string]*Prim{"roundingIncrement": nlNum(10.9)},
			func(o *NumberOptions) { o.RoundingIncrement, o.MaximumFractionDigits = 10, 0 }},
		{"trailingZeroDisplay auto", map[string]*Prim{"trailingZeroDisplay": nlStr("auto")}, nil},
		{"trailingZeroDisplay stripIfInteger", map[string]*Prim{"trailingZeroDisplay": nlStr("stripIfInteger")},
			func(o *NumberOptions) { o.StripIfInteger = true }},
		{"compactDisplay short", map[string]*Prim{"compactDisplay": nlStr("short")}, nil},
		{"compactDisplay long", map[string]*Prim{"compactDisplay": nlStr("long")}, nil},
	}
	for _, tc := range cases {
		got, err := ResolveNumberOptions(nlRequest(t, tc.opts))
		if err != nil {
			t.Errorf("%s: unexpected error %v", tc.name, err)
			continue
		}
		want := nlDefaults()
		if tc.want != nil {
			tc.want(&want)
		}
		if got != want {
			t.Errorf("%s:\n got  %+v\n want %+v", tc.name, got, want)
		}
	}
}

func TestResolveNumberOptionsIncrements(t *testing.T) {
	for _, inc := range []uint16{1, 2, 5, 10, 20, 25, 50, 100, 200, 250, 500, 1000, 2000, 2500, 5000} {
		got, err := ResolveNumberOptions(nlRequest(t, map[string]*Prim{"roundingIncrement": nlNum(float64(inc))}))
		if err != nil {
			t.Errorf("roundingIncrement %d: unexpected error %v", inc, err)
			continue
		}
		wantMax := uint8(0)
		if inc == 1 {
			wantMax = 3
		}
		if got.RoundingIncrement != inc || got.MaximumFractionDigits != wantMax || got.MinimumFractionDigits != 0 {
			t.Errorf("roundingIncrement %d: got %+v", inc, got)
		}
	}
}

func TestResolveNumberOptionsRoundingModes(t *testing.T) {
	modes := map[string]RoundingMode{
		"ceil": RoundingCeil, "floor": RoundingFloor, "expand": RoundingExpand, "trunc": RoundingTrunc,
		"halfCeil": RoundingHalfCeil, "halfFloor": RoundingHalfFloor, "halfExpand": RoundingHalfExpand,
		"halfTrunc": RoundingHalfTrunc, "halfEven": RoundingHalfEven,
	}
	for name, want := range modes {
		got, err := ResolveNumberOptions(nlRequest(t, map[string]*Prim{"roundingMode": nlStr(name)}))
		if err != nil || got.RoundingMode != want {
			t.Errorf("roundingMode %q = (%d, %v), want %d", name, got.RoundingMode, err, want)
		}
	}
}

func TestResolveNumberOptionsSignDisplay(t *testing.T) {
	signs := map[string]SignDisplay{
		"auto": SignDisplayAuto, "never": SignDisplayNever, "always": SignDisplayAlways,
		"exceptZero": SignDisplayExceptZero, "negative": SignDisplayNegative,
	}
	for name, want := range signs {
		got, err := ResolveNumberOptions(nlRequest(t, map[string]*Prim{"signDisplay": nlStr(name)}))
		if err != nil || got.SignDisplay != want {
			t.Errorf("signDisplay %q = (%d, %v), want %d", name, got.SignDisplay, err, want)
		}
	}
}

func TestResolveNumberOptionsUseGrouping(t *testing.T) {
	cases := []struct {
		name string
		val  *Prim
		want Grouping
	}{
		{"true", nlBool(true), GroupingAlways},
		{"false", nlBool(false), GroupingNever},
		{"null", nlNull(), GroupingNever},
		{"zero", nlNum(0), GroupingNever},
		{"NaN", nlNum(math.NaN()), GroupingNever},
		{"empty string", nlStr(""), GroupingNever},
		{"bigint zero", nlBig("0"), GroupingNever},
		{"string always", nlStr("always"), GroupingAlways},
		{"string auto", nlStr("auto"), GroupingAuto},
		{"string min2", nlStr("min2"), GroupingMin2},
		{"string true", nlStr("true"), GroupingAuto},
		{"string false", nlStr("false"), GroupingAuto},
		{"object always", nlObj("always"), GroupingAlways},
	}
	for _, tc := range cases {
		got, err := ResolveNumberOptions(nlRequest(t, map[string]*Prim{"useGrouping": tc.val}))
		if err != nil || got.UseGrouping != tc.want {
			t.Errorf("useGrouping %s = (%d, %v), want %d", tc.name, got.UseGrouping, err, tc.want)
		}
	}
}

// ---------- locale tags ----------

func TestLocaleOf(t *testing.T) {
	cases := []struct {
		tags    []string
		want    string
		wantErr string
	}{
		{nil, DefaultLocale, ""},
		{[]string{}, "en-US", ""},
		{[]string{"de-DE"}, "de-DE", ""},
		{[]string{"fr", "de-DE"}, "fr", ""},
		{[]string{"de", "bad tag!"}, "", "invalid language tag: bad tag!"},
		{[]string{""}, "", "invalid language tag: "},
		{[]string{"e", "en"}, "", "invalid language tag: e"},
	}
	for _, tc := range cases {
		got, err := localeOf(tc.tags)
		switch {
		case tc.wantErr != "":
			if err == nil || err.Kind != LocaleRangeError || err.Message != tc.wantErr {
				t.Errorf("localeOf(%q) err = %v, want RangeError %q", tc.tags, err, tc.wantErr)
			}
		case err != nil || got != tc.want:
			t.Errorf("localeOf(%q) = (%q, %v), want %q", tc.tags, got, err, tc.want)
		}
	}
}

// TestLocaleOfTags verifies valid and invalid BCP 47 locale tags through localeOf.
func TestLocaleOfTags(t *testing.T) {
	valid := []string{
		"en", "eng", "EN-us", "en-US", "zh-Hant", "zh-Hant-TW", "es-419",
		"de-1996", "en-1abc", "sl-rozaj-biske", "de-DE-1901-u-co-phonebk",
		"en-US-u-nu-arab", "en-u-ca-gregory-nu-latn", "de-t-en", "en-a-bbb-u-cc", "en-t-de-u-nu-latn",
		"en-x-private", "en-US-x-a-b", "en-u-nu-latn-x-foo", "en-x-abcdefgh", "en-x-1",
	}
	for _, tag := range valid {
		got, err := localeOf([]string{tag})
		if err != nil || got != tag {
			t.Errorf("localeOf([%q]) = (%q, %v), want (%q, nil)", tag, got, err, tag)
		}
	}
	invalid := []string{
		"", "-en", "en-", "e", "abcd", "abcdefghi", "e1", "123", "en_US", "en--US", "en-US-US",
		"en-Latn-Latn", "en-US-!!", "en-US-u", "en-u-a", "en-u-abcdefghi", "en-u-nu-latn-u-ca-gregory",
		"en-U-nu-latn-u-ca-gregory", "de-1996-1996", "sl-rozaj-ROZAJ", "en-x", "en-x-abcdefghi", "en-x-a!b",
		"en-u-nu-latn-x", "en-é", "en-!-abc",
	}
	for _, tag := range invalid {
		if _, err := localeOf([]string{tag}); err == nil || err.Kind != LocaleRangeError {
			t.Errorf("localeOf([%q]) err = %v, want RangeError", tag, err)
		}
	}
}

func TestASCIIPredicates(t *testing.T) {
	if isASCIIAlpha("") || isASCIIDigits("") || isASCIIAlnum("") {
		t.Error("empty strings must not satisfy ASCII predicates")
	}
	if !isASCIIAlpha("AbZz") || isASCIIAlpha("ab1") || isASCIIAlpha("a@") || isASCIIAlpha("a[") {
		t.Error("isASCIIAlpha")
	}
	if !isASCIIDigits("0129") || isASCIIDigits("12a") {
		t.Error("isASCIIDigits")
	}
	if !isASCIIAlnum("aZ09") || isASCIIAlnum("a-b") || isASCIIAlnum("a/") {
		t.Error("isASCIIAlnum")
	}
}

func TestExtractLocaleNu(t *testing.T) {
	cases := map[string]string{
		"en":                        "",
		"en-US-u-nu-arab":           "arab",
		"EN-U-NU-DEVA":              "deva",
		"en-u-ca-gregory-nu-thai":   "thai",
		"en-t-nu-arab":              "",
		"en-t-de-u-nu-beng":         "beng",
		"en-u-nu":                   "",
		"en-x-nu-arab":              "",
		"en-u-ca-gregory-x-nu-arab": "",
	}
	for tag, want := range cases {
		if got := extractLocaleNu(tag); got != want {
			t.Errorf("extractLocaleNu(%q) = %q, want %q", tag, got, want)
		}
	}
}

func TestDigitZeroFor(t *testing.T) {
	cases := map[string]rune{
		"latn": '0', "arab": '\u0660', "arabext": '\u06f0', "beng": '\u09e6', "deva": '\u0966',
		"gujr": '\u0ae6', "guru": '\u0a66', "knda": '\u0ce6', "mlym": '\u0d66', "orya": '\u0b66',
		"tamldec": '\u0be6', "telu": '\u0c66', "thai": '\u0e50', "tibt": '\u0f20', "fullwide": '\uff10',
		"ARAB": '\u0660',
	}
	for nu, want := range cases {
		if got, ok := digitZeroFor(nu); !ok || got != want {
			t.Errorf("digitZeroFor(%q) = (%U, %v), want %U", nu, got, ok, want)
		}
	}
	for _, nu := range []string{"", "hanidec", "bogus"} {
		if _, ok := digitZeroFor(nu); ok {
			t.Errorf("digitZeroFor(%q) reported digit data", nu)
		}
	}
}

// ---------- FormatNumber ----------

func TestFormatNumberSpecialValues(t *testing.T) {
	negZero := math.Copysign(0, -1)
	cases := []struct {
		name string
		in   float64
		sign SignDisplay
		tags []string
		want string
	}{
		{"NaN", math.NaN(), SignDisplayAuto, nil, "NaN"},
		{"NaN always", math.NaN(), SignDisplayAlways, nil, "+NaN"},
		{"NaN exceptZero", math.NaN(), SignDisplayExceptZero, nil, "NaN"},
		{"NaN never", math.NaN(), SignDisplayNever, nil, "NaN"},
		{"NaN de", math.NaN(), SignDisplayAuto, []string{"de-DE"}, "NaN"},
		{"+Inf", math.Inf(1), SignDisplayAuto, nil, "\u221e"},
		{"-Inf", math.Inf(-1), SignDisplayAuto, nil, "-\u221e"},
		{"+Inf always", math.Inf(1), SignDisplayAlways, nil, "+\u221e"},
		{"+Inf exceptZero", math.Inf(1), SignDisplayExceptZero, nil, "+\u221e"},
		{"-Inf never", math.Inf(-1), SignDisplayNever, nil, "\u221e"},
		{"-Inf negative", math.Inf(-1), SignDisplayNegative, nil, "-\u221e"},
		{"-Inf typographic minus", math.Inf(-1), SignDisplayAuto, []string{"sv-SE"}, "\u2212\u221e"},
		{"+0", 0, SignDisplayAuto, nil, "0"},
		{"-0", negZero, SignDisplayAuto, nil, "-0"},
		{"+0 always", 0, SignDisplayAlways, nil, "+0"},
		{"-0 always", negZero, SignDisplayAlways, nil, "-0"},
		{"-0 never", negZero, SignDisplayNever, nil, "0"},
		{"+0 exceptZero", 0, SignDisplayExceptZero, nil, "0"},
		{"-0 exceptZero", negZero, SignDisplayExceptZero, nil, "0"},
		{"-0 negative", negZero, SignDisplayNegative, nil, "0"},
		{"5 exceptZero", 5, SignDisplayExceptZero, nil, "+5"},
		{"-5 exceptZero", -5, SignDisplayExceptZero, nil, "-5"},
		{"5 always", 5, SignDisplayAlways, nil, "+5"},
		{"-5 never", -5, SignDisplayNever, nil, "5"},
		{"5 negative", 5, SignDisplayNegative, nil, "5"},
		{"-5 negative", -5, SignDisplayNegative, nil, "-5"},
		{"-5 auto", -5, SignDisplayAuto, nil, "-5"},
		{"-0.0001 rounds to -0", -0.0001, SignDisplayAuto, nil, "-0"},
		{"-0.0001 negative", -0.0001, SignDisplayNegative, nil, "0"},
		{"-0.0001 exceptZero", -0.0001, SignDisplayExceptZero, nil, "0"},
	}
	for _, tc := range cases {
		got := nlFormat(t, NumericNumber(tc.in), tc.tags, func(o *NumberOptions) { o.SignDisplay = tc.sign })
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestFormatNumberValues(t *testing.T) {
	cases := []struct {
		name   string
		in     Numeric
		mutate func(*NumberOptions)
		want   string
	}{
		{"integer", NumericNumber(1234567), nil, "1,234,567"},
		{"fraction rounded", NumericNumber(1234.5678), nil, "1,234.568"},
		{"small fraction", NumericNumber(0.5), nil, "0.5"},
		{"tiny rounds to zero", NumericNumber(0.0001), nil, "0"},
		{"negative", NumericNumber(-9876.54321), nil, "-9,876.543"},
		{"large exponent", NumericNumber(1e21), nil, "1,000,000,000,000,000,000,000"},
		{"small exponent", NumericNumber(1.5e-7), nlFrac(0, 10), "0.00000015"},
		{"max safe integer", NumericNumber(9007199254740991), nil, "9,007,199,254,740,991"},
		{"round-trip digits", NumericNumber(0.1), nlFrac(0, 20), "0.1"},
		{"carry", NumericNumber(9.9999), nil, "10"},
		{"bigint", NumericBigInt("12345678901234567890"), nil, "12,345,678,901,234,567,890"},
		{"negative bigint", NumericBigInt("-42"), nil, "-42"},
		{"huge bigint", NumericBigInt("1" + strings.Repeat("0", 40)),
			func(o *NumberOptions) { o.UseGrouping = GroupingNever }, "1" + strings.Repeat("0", 40)},
		{"bigint zero", NumericBigInt("0"), nil, "0"},
		{"bigint with fraction digits", NumericBigInt("5"), nlFrac(2, 2), "5.00"},
		{"bigint significant", NumericBigInt("123456"),
			func(o *NumberOptions) { o.RoundingType, o.MaximumSignificantDigits = RoundingTypeSignificantDigits, 2 }, "120,000"},
		{"unparseable bigint", NumericBigInt("abc"), nil, "abc"},
		{"empty bigint", NumericBigInt(""), nil, ""},
		{"minimum fraction padding", NumericNumber(1.5), nlFrac(3, 3), "1.500"},
		{"zero padded", NumericNumber(0), nlFrac(2, 2), "0.00"},
		{"increment zero treated as one", NumericNumber(1.2345), func(o *NumberOptions) { o.RoundingIncrement = 0 }, "1.235"},
	}
	for _, tc := range cases {
		if got := nlFormat(t, tc.in, nil, tc.mutate); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestFormatNumberRoundingModes(t *testing.T) {
	type row struct {
		in   float64
		want [9]string // ceil, floor, expand, trunc, halfCeil, halfFloor, halfExpand, halfTrunc, halfEven
	}
	rows := []row{
		{2.5, [9]string{"3", "2", "3", "2", "3", "2", "3", "2", "2"}},
		{-2.5, [9]string{"-2", "-3", "-3", "-2", "-2", "-3", "-3", "-2", "-2"}},
		{3.5, [9]string{"4", "3", "4", "3", "4", "3", "4", "3", "4"}},
		{-3.5, [9]string{"-3", "-4", "-4", "-3", "-3", "-4", "-4", "-3", "-4"}},
		{2.4, [9]string{"3", "2", "3", "2", "2", "2", "2", "2", "2"}},
		{2.6, [9]string{"3", "2", "3", "2", "3", "3", "3", "3", "3"}},
		{-2.6, [9]string{"-2", "-3", "-3", "-2", "-3", "-3", "-3", "-3", "-3"}},
		{-0.4, [9]string{"-0", "-1", "-1", "-0", "-0", "-0", "-0", "-0", "-0"}},
		{7, [9]string{"7", "7", "7", "7", "7", "7", "7", "7", "7"}},
	}
	modes := []RoundingMode{
		RoundingCeil, RoundingFloor, RoundingExpand, RoundingTrunc,
		RoundingHalfCeil, RoundingHalfFloor, RoundingHalfExpand, RoundingHalfTrunc, RoundingHalfEven,
	}
	for _, r := range rows {
		for i, mode := range modes {
			got := nlFormat(t, NumericNumber(r.in), nil, func(o *NumberOptions) {
				o.MaximumFractionDigits, o.RoundingMode = 0, mode
			})
			if got != r.want[i] {
				t.Errorf("%v with mode %d: got %q, want %q", r.in, mode, got, r.want[i])
			}
		}
	}
	// Ties at a fractional position and with significant digits.
	fracCases := []struct {
		in   float64
		mode RoundingMode
		want string
	}{
		{1.25, RoundingHalfEven, "1.2"},
		{1.35, RoundingHalfEven, "1.4"},
		{1.25, RoundingHalfExpand, "1.3"},
		{-1.25, RoundingHalfCeil, "-1.2"},
		{-1.25, RoundingHalfFloor, "-1.3"},
		{1.21, RoundingCeil, "1.3"},
		{-1.29, RoundingTrunc, "-1.2"},
	}
	for _, tc := range fracCases {
		got := nlFormat(t, NumericNumber(tc.in), nil, func(o *NumberOptions) {
			o.MaximumFractionDigits, o.RoundingMode = 1, tc.mode
		})
		if got != tc.want {
			t.Errorf("%v at one fraction digit, mode %d: got %q, want %q", tc.in, tc.mode, got, tc.want)
		}
	}
	bigCases := []struct {
		in   string
		mode RoundingMode
		want string
	}{
		{"125", RoundingHalfEven, "120"},
		{"135", RoundingHalfEven, "140"},
		{"-125", RoundingHalfExpand, "-130"},
		{"-121", RoundingFloor, "-130"},
		{"121", RoundingCeil, "130"},
	}
	for _, tc := range bigCases {
		got := nlFormat(t, NumericBigInt(tc.in), nil, func(o *NumberOptions) {
			o.RoundingType, o.MaximumSignificantDigits, o.RoundingMode = RoundingTypeSignificantDigits, 2, tc.mode
		})
		if got != tc.want {
			t.Errorf("BigInt %s at two significant digits, mode %d: got %q, want %q", tc.in, tc.mode, got, tc.want)
		}
	}
}

func TestFormatNumberRoundingTypes(t *testing.T) {
	sig := func(minSig, maxSig uint8) func(*NumberOptions) {
		return func(o *NumberOptions) {
			o.RoundingType = RoundingTypeSignificantDigits
			o.MinimumSignificantDigits, o.MaximumSignificantDigits = minSig, maxSig
		}
	}
	priority := func(rt RoundingType) func(*NumberOptions) {
		return func(o *NumberOptions) {
			o.RoundingType = rt
			o.MaximumSignificantDigits, o.MaximumFractionDigits = 2, 2
		}
	}
	cases := []struct {
		name   string
		in     float64
		mutate func(*NumberOptions)
		want   string
	}{
		{"fraction digits", 1.23456, nlFrac(0, 2), "1.23"},
		{"fraction digits trims zeros", 1.10, nlFrac(0, 2), "1.1"},
		{"fraction digits pads", 1, nlFrac(2, 4), "1.00"},
		{"significant large", 123456, sig(1, 3), "123,000"},
		{"significant small", 0.0012345, sig(1, 3), "0.00123"},
		{"significant carry", 9.996, sig(1, 3), "10"},
		{"significant pads", 1.5, sig(5, 5), "1.5000"},
		{"significant zero pads", 0, sig(3, 21), "0.00"},
		{"significant 21 digits", 0.1, sig(1, 21), "0.1"},
		{"morePrecision picks fraction", 1.2345, priority(RoundingTypeMorePrecision), "1.23"},
		{"lessPrecision picks significant", 1.2345, priority(RoundingTypeLessPrecision), "1.2"},
		{"morePrecision large", 123.456, priority(RoundingTypeMorePrecision), "123.46"},
		{"lessPrecision large", 123.456, priority(RoundingTypeLessPrecision), "120"},
		{"morePrecision picks significant", 0.0012345, priority(RoundingTypeMorePrecision), "0.0012"},
		{"lessPrecision picks fraction", 0.0012345, priority(RoundingTypeLessPrecision), "0"},
	}
	for _, tc := range cases {
		if got := nlFormat(t, NumericNumber(tc.in), nil, tc.mutate); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestFormatNumberRoundingIncrement(t *testing.T) {
	inc := func(n uint16, frac uint8, mode RoundingMode) func(*NumberOptions) {
		return func(o *NumberOptions) {
			o.RoundingIncrement, o.MinimumFractionDigits, o.MaximumFractionDigits, o.RoundingMode = n, frac, frac, mode
		}
	}
	cases := []struct {
		name   string
		in     float64
		mutate func(*NumberOptions)
		want   string
	}{
		{"1", 1.234, inc(1, 2, RoundingHalfExpand), "1.23"},
		{"2 down", 1.25, inc(2, 1, RoundingHalfExpand), "1.2"},
		{"2 tie up", 1.3, inc(2, 1, RoundingHalfExpand), "1.4"},
		{"5 up", 1.23, inc(5, 2, RoundingHalfExpand), "1.25"},
		{"5 down", 1.22, inc(5, 2, RoundingHalfExpand), "1.20"},
		{"5 ceil", 1.21, inc(5, 2, RoundingCeil), "1.25"},
		{"10", 1234, inc(10, 0, RoundingHalfExpand), "1,230"},
		{"10 tie", 1235, inc(10, 0, RoundingHalfExpand), "1,240"},
		{"10 at fraction", 1.234, inc(10, 2, RoundingHalfExpand), "1.20"},
		{"25 up", 1.13, inc(25, 2, RoundingHalfExpand), "1.25"},
		{"25 down", 1.12, inc(25, 2, RoundingHalfExpand), "1.00"},
		{"25 halfEven odd", 0.375, inc(25, 2, RoundingHalfEven), "0.50"},
		{"25 halfEven even", 0.125, inc(25, 2, RoundingHalfEven), "0.00"},
		{"25 halfExpand", 0.125, inc(25, 2, RoundingHalfExpand), "0.25"},
		{"50 tie", 1225, inc(50, 0, RoundingHalfExpand), "1,250"},
		{"50 halfEven", 1225, inc(50, 0, RoundingHalfEven), "1,200"},
		{"50 negative", -1230, inc(50, 0, RoundingHalfExpand), "-1,250"},
		{"100 down", 149, inc(100, 0, RoundingHalfExpand), "100"},
		{"100 up", 150, inc(100, 0, RoundingHalfExpand), "200"},
		{"100 trunc", 199, inc(100, 0, RoundingTrunc), "100"},
		{"100 floor negative", -101, inc(100, 0, RoundingFloor), "-200"},
		{"5000", 7499, inc(5000, 0, RoundingHalfExpand), "5,000"},
	}
	for _, tc := range cases {
		if got := nlFormat(t, NumericNumber(tc.in), nil, tc.mutate); got != tc.want {
			t.Errorf("increment %s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	if got := nlFormat(t, NumericBigInt("1234"), nil, inc(100, 0, RoundingHalfExpand)); got != "1,200" {
		t.Errorf("BigInt increment 100: got %q", got)
	}
}

func TestFormatNumberStripAndMinimumInteger(t *testing.T) {
	cases := []struct {
		name   string
		in     float64
		mutate func(*NumberOptions)
		want   string
	}{
		{"strip integer", 1, func(o *NumberOptions) { o.MinimumFractionDigits, o.StripIfInteger = 2, true }, "1"},
		{"strip rounded integer", 1.0001, func(o *NumberOptions) { o.MinimumFractionDigits, o.StripIfInteger = 2, true }, "1"},
		{"keep non-integer", 1.5, func(o *NumberOptions) { o.MinimumFractionDigits, o.StripIfInteger = 2, true }, "1.50"},
		{"no strip", 1, func(o *NumberOptions) { o.MinimumFractionDigits = 2 }, "1.00"},
		{"min integer", 5, func(o *NumberOptions) { o.MinimumIntegerDigits = 3 }, "005"},
		{"min integer with fraction", 0.5, func(o *NumberOptions) { o.MinimumIntegerDigits = 3 }, "000.5"},
		{"min integer grouped", 1234, func(o *NumberOptions) { o.MinimumIntegerDigits = 5 }, "01,234"},
		{"min integer negative", -7, func(o *NumberOptions) { o.MinimumIntegerDigits = 2 }, "-07"},
		{"min integer already met", 123, func(o *NumberOptions) { o.MinimumIntegerDigits = 2 }, "123"},
	}
	for _, tc := range cases {
		if got := nlFormat(t, NumericNumber(tc.in), nil, tc.mutate); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestFormatNumberGrouping(t *testing.T) {
	cases := []struct {
		tag  string
		in   float64
		mode Grouping
		want string
	}{
		{"en-US", 123, GroupingAuto, "123"},
		{"en-US", 1234, GroupingAuto, "1,234"},
		{"en-US", 1234, GroupingAlways, "1,234"},
		{"en-US", 1234, GroupingMin2, "1234"},
		{"en-US", 12345, GroupingMin2, "12,345"},
		{"en-US", 1234567, GroupingNever, "1234567"},
		{"es-ES", 1234, GroupingAuto, "1234"},
		{"es-ES", 12345, GroupingAuto, "12.345"},
		{"es-ES", 1234, GroupingAlways, "1.234"},
		{"es-ES", 1234, GroupingMin2, "1234"},
		{"es-ES", 12345, GroupingNever, "12345"},
		{"pl-PL", 1234, GroupingAuto, "1234"},
		{"pl-PL", 12345, GroupingAuto, "12\u00a0345"},
		{"pt-PT", 1234, GroupingAuto, "1234"},
		{"pt-PT", 1234, GroupingAlways, "1\u00a0234"},
		{"hi-IN", 1234567, GroupingAuto, "12,34,567"},
		{"hi-IN", 1234567, GroupingAlways, "12,34,567"},
		{"hi-IN", 1234, GroupingMin2, "1234"},
		{"hi-IN", 12345, GroupingMin2, "12,345"},
		{"en-IN", 123456789, GroupingAuto, "12,34,56,789"},
	}
	for _, tc := range cases {
		got := nlFormat(t, NumericNumber(tc.in), []string{tc.tag}, func(o *NumberOptions) { o.UseGrouping = tc.mode })
		if got != tc.want {
			t.Errorf("%s %v grouping %d: got %q, want %q", tc.tag, tc.in, tc.mode, got, tc.want)
		}
	}
}

func TestFormatNumberLocaleSymbols(t *testing.T) {
	const in = -1234567.891
	cases := []struct {
		tags []string
		want string
	}{
		{nil, "-1,234,567.891"},
		{[]string{"en-US"}, "-1,234,567.891"},
		{[]string{"en-GB"}, "-1,234,567.891"},
		{[]string{"en-IN"}, "-12,34,567.891"},
		{[]string{"en-Latn-IN"}, "-12,34,567.891"},
		{[]string{"hi-IN"}, "-12,34,567.891"},
		{[]string{"hi"}, "-12,34,567.891"},
		{[]string{"de-DE"}, "-1.234.567,891"},
		{[]string{"de"}, "-1.234.567,891"},
		{[]string{"de-u-nu-latn"}, "-1.234.567,891"},
		{[]string{"de-CH"}, "-1\u2019234\u2019567.891"},
		{[]string{"de-LI"}, "-1\u2019234\u2019567.891"},
		{[]string{"de-AT"}, "-1\u00a0234\u00a0567,891"},
		{[]string{"nl-NL"}, "-1.234.567,891"},
		{[]string{"da"}, "-1.234.567,891"},
		{[]string{"el"}, "-1.234.567,891"},
		{[]string{"tr"}, "-1.234.567,891"},
		{[]string{"vi"}, "-1.234.567,891"},
		{[]string{"id"}, "-1.234.567,891"},
		{[]string{"it-IT"}, "-1.234.567,891"},
		{[]string{"es-ES"}, "-1.234.567,891"},
		{[]string{"es"}, "-1.234.567,891"},
		{[]string{"es-MX"}, "-1,234,567.891"},
		{[]string{"es-US"}, "-1,234,567.891"},
		{[]string{"fr-FR"}, "-1\u202f234\u202f567,891"},
		{[]string{"fr-CA"}, "-1\u202f234\u202f567,891"},
		{[]string{"ru-RU"}, "-1\u00a0234\u00a0567,891"},
		{[]string{"pl"}, "-1\u00a0234\u00a0567,891"},
		{[]string{"cs"}, "-1\u00a0234\u00a0567,891"},
		{[]string{"uk"}, "-1\u00a0234\u00a0567,891"},
		{[]string{"sv-SE"}, "\u22121\u00a0234\u00a0567,891"},
		{[]string{"fi"}, "\u22121\u00a0234\u00a0567,891"},
		{[]string{"nb"}, "\u22121\u00a0234\u00a0567,891"},
		{[]string{"no"}, "\u22121\u00a0234\u00a0567,891"},
		{[]string{"nn"}, "\u22121\u00a0234\u00a0567,891"},
		{[]string{"pt-BR"}, "-1.234.567,891"},
		{[]string{"pt-PT"}, "-1\u00a0234\u00a0567,891"},
		{[]string{"ja-JP"}, "-1,234,567.891"},
		{[]string{"DE-de"}, "-1.234.567,891"},
		{[]string{"fr", "de"}, "-1\u202f234\u202f567,891"},
		// An invalid tag formats for the default locale.
		{[]string{"not a tag"}, "-1,234,567.891"},
	}
	for _, tc := range cases {
		if got := nlFormat(t, NumericNumber(in), tc.tags, nil); got != tc.want {
			t.Errorf("%v: got %q, want %q", tc.tags, got, tc.want)
		}
	}
}

func TestFormatNumberNumberingSystems(t *testing.T) {
	const in = 1234.5
	cases := []struct {
		name string
		tags []string
		nu   string
		want string
	}{
		{"latn option", nil, "latn", "1,234.5"},
		{"arab option", nil, "arab", "\u0661,\u0662\u0663\u0664.\u0665"},
		{"arabext option", nil, "arabext", "\u06f1,\u06f2\u06f3\u06f4.\u06f5"},
		{"deva option", nil, "deva", "\u0967,\u0968\u0969\u096a.\u096b"},
		{"beng option", nil, "beng", "\u09e7,\u09e8\u09e9\u09ea.\u09eb"},
		{"thai option", nil, "thai", "\u0e51,\u0e52\u0e53\u0e54.\u0e55"},
		{"fullwide option", nil, "fullwide", "\uff11,\uff12\uff13\uff14.\uff15"},
		{"locale extension", []string{"en-US-u-nu-arab"}, "", "\u0661,\u0662\u0663\u0664.\u0665"},
		{"locale extension with other keys", []string{"en-u-ca-gregory-nu-deva"}, "", "\u0967,\u0968\u0969\u096a.\u096b"},
		{"option overrides locale", []string{"en-US-u-nu-arab"}, "latn", "1,234.5"},
		{"unsupported option falls back to locale", []string{"en-US-u-nu-deva"}, "hanidec", "\u0967,\u0968\u0969\u096a.\u096b"},
		{"unsupported option and locale", []string{"en-US-u-nu-bogus"}, "bogus", "1,234.5"},
		{"locale numbering with locale symbols", []string{"de-DE-u-nu-arab"}, "", "\u0661.\u0662\u0663\u0664,\u0665"},
		{"bengali default digits", []string{"bn"}, "", "\u09e7,\u09e8\u09e9\u09ea.\u09eb"},
		{"bengali region default digits", []string{"bn-IN"}, "", "\u09e7,\u09e8\u09e9\u09ea.\u09eb"},
		{"bengali with latn extension", []string{"bn-u-nu-latn"}, "", "1,234.5"},
		{"bengali with latn option", []string{"bn"}, "latn", "1,234.5"},
		{"bengali with unsupported option", []string{"bn"}, "bogus", "\u09e7,\u09e8\u09e9\u09ea.\u09eb"},
		{"hindi defaults to latin", []string{"hi-IN"}, "", "1,234.5"},
		{"hindi with deva", []string{"hi-IN-u-nu-deva"}, "", "\u0967,\u0968\u0969\u096a.\u096b"},
	}
	for _, tc := range cases {
		got := nlFormat(t, NumericNumber(in), tc.tags, func(o *NumberOptions) { o.NumberingSystem = tc.nu })
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	if got := nlFormat(t, NumericNumber(1234567), []string{"bn"}, nil); got != "\u09e7\u09e8,\u09e9\u09ea,\u09eb\u09ec\u09ed" {
		t.Errorf("bn Indian grouping: got %q", got)
	}
	if got := nlFormat(t, NumericNumber(-1234), []string{"de-CH-u-nu-arab"}, nil); got != "-\u0661\u2019\u0662\u0663\u0664" {
		t.Errorf("multi-byte separator transliteration: got %q", got)
	}
}

// ---------- NumberToLocaleString ----------

func TestNumberToLocaleStringWithoutProvider(t *testing.T) {
	vm := newTestVM()
	cases := []struct {
		in   Numeric
		args []Value
		want string
	}{
		{NumericNumber(1234.5), nil, "1234.5"},
		{NumericNumber(math.NaN()), nil, "NaN"},
		{NumericNumber(1e21), nil, "1e+21"},
		{NumericBigInt("-12"), nil, "-12"},
		// Arguments, even invalid ones, are ignored without a provider.
		{NumericNumber(1234.5), []Value{StrValue("not a tag"), NullValue()}, "1234.5"},
	}
	for _, tc := range cases {
		v, err := NumberToLocaleString(vm, tc.in, tc.args, "Number.prototype.toLocaleString")
		wantStr(t, "fallback", v, err, tc.want)
	}
	if vm.convertCalls != 0 || vm.readingCalls != 0 {
		t.Errorf("fallback read arguments: convert=%d reading=%d", vm.convertCalls, vm.readingCalls)
	}
}

func TestNumberToLocaleStringWithProvider(t *testing.T) {
	const method = "Number.prototype.toLocaleString"
	vm := newTestVM()
	vm.locale = &testLocaleProvider{}

	call := func(in Numeric, args ...Value) (Value, error) {
		return NumberToLocaleString(vm, in, args, method)
	}

	v, err := call(NumericNumber(1234.5))
	wantStr(t, "no arguments", v, err, "1,234.5")
	if vm.finishCalls == 0 {
		t.Error("FinishConversion was not called")
	}
	v, err = call(NumericNumber(1234.5), StrValue("de-DE"))
	wantStr(t, "string locale", v, err, "1.234,5")
	v, err = call(NumericNumber(1234.5), vm.newArray(StrValue("fr-FR"), StrValue("de")))
	wantStr(t, "array locales", v, err, "1\u202f234,5")
	if got := strings.Join(vm.locale.lastTags, ","); got != "fr-FR,de" {
		t.Errorf("provider tags = %q", got)
	}
	v, err = call(NumericNumber(1234.5), UndefValue(), vm.newObject(map[string]Value{
		"minimumFractionDigits": NumValue(2),
	}))
	wantStr(t, "minimumFractionDigits", v, err, "1,234.50")
	v, err = call(NumericNumber(1234.5), UndefValue(), vm.newObject(map[string]Value{
		"useGrouping": BoolValue(false),
	}))
	wantStr(t, "useGrouping false", v, err, "1234.5")
	v, err = call(NumericBigInt("1234567"), StrValue("en-IN"))
	wantStr(t, "bigint", v, err, "12,34,567")
	v, err = call(NumericNumber(1234.5), UndefValue(), vm.newObject(map[string]Value{
		"numberingSystem": StrValue("arab"), "signDisplay": StrValue("always"),
	}))
	wantStr(t, "numberingSystem and signDisplay", v, err, "+\u0661,\u0662\u0663\u0664.\u0665")
	if vm.locale.lastNumber == nil || vm.locale.lastNumber.NumberingSystem != "arab" ||
		vm.locale.lastNumber.SignDisplay != SignDisplayAlways {
		t.Errorf("provider options = %+v", vm.locale.lastNumber)
	}
	// A non-object options value is ignored.
	v, err = call(NumericNumber(1.5), UndefValue(), StrValue("ignored"))
	wantStr(t, "string options", v, err, "1.5")
	// An option that converts to undefined is treated as absent.
	v, err = call(NumericNumber(1.5), UndefValue(), vm.newObject(map[string]Value{
		"style": vm.newPrimObject(func(Hint) (Value, error) { return UndefValue(), nil }),
	}))
	wantStr(t, "undefined after conversion", v, err, "1.5")
}

func TestNumberToLocaleStringGettersAndHints(t *testing.T) {
	vm := newTestVM()
	vm.locale = &testLocaleProvider{}

	var order []string
	opts := vm.newObject(nil)
	obj := vm.objects[opts.Obj]
	obj.getters = map[string]func() Value{}
	for _, name := range []string{"signDisplay", "minimumFractionDigits", "localeMatcher"} {
		obj.getters[name] = func() Value {
			order = append(order, name)
			switch name {
			case "minimumFractionDigits":
				// Numeric options convert with the number hint.
				return vm.newPrimObject(func(h Hint) (Value, error) {
					if h == HintNumber {
						return NumValue(2), nil
					}
					return StrValue("not a number"), nil
				})
			case "signDisplay":
				// String options convert with the string hint.
				return vm.newPrimObject(func(h Hint) (Value, error) {
					if h == HintString {
						return StrValue("exceptZero"), nil
					}
					return StrValue("bogus"), nil
				})
			default:
				return StrValue("lookup")
			}
		}
	}
	v, err := NumberToLocaleString(vm, NumericNumber(1234.5), []Value{UndefValue(), opts}, "Number.prototype.toLocaleString")
	wantStr(t, "getters", v, err, "+1,234.50")
	if got := strings.Join(order, ","); got != "localeMatcher,minimumFractionDigits,signDisplay" {
		t.Errorf("getter order = %q", got)
	}
	if vm.readingCalls == 0 || vm.convertCalls == 0 {
		t.Errorf("options not read through the VM: reading=%d convert=%d", vm.readingCalls, vm.convertCalls)
	}
}

func TestNumberToLocaleStringErrors(t *testing.T) {
	const method = "BigInt.prototype.toLocaleString"
	opaque := func(vm *testVM) Value {
		inner := vm.newObject(nil)
		return vm.newPrimObject(func(Hint) (Value, error) { return inner, nil })
	}
	cases := []struct {
		name      string
		setup     func(*testVM)
		args      func(*testVM) []Value
		errName   string
		errSubstr string
	}{
		{"null locales", nil, func(*testVM) []Value { return []Value{NullValue()} },
			"TypeError", "Cannot convert undefined or null to object."},
		{"null options", nil, func(*testVM) []Value { return []Value{UndefValue(), NullValue()} },
			"TypeError", "Cannot convert undefined or null to object."},
		{"invalid locale", nil, func(*testVM) []Value { return []Value{StrValue("bad tag!")} },
			"RangeError", "invalid language tag: bad tag!"},
		{"invalid locale in list", nil, func(vm *testVM) []Value {
			return []Value{vm.newArray(StrValue("en"), StrValue("x"))}
		}, "RangeError", "invalid language tag: x"},
		{"symbol locale", nil, func(*testVM) []Value { return []Value{SymValue()} },
			"TypeError", "Cannot convert a symbol to a string"},
		{"unsupported style", nil, func(vm *testVM) []Value {
			return []Value{UndefValue(), vm.newObject(map[string]Value{"style": StrValue("percent")})}
		}, "RangeError", method + ": style \"percent\" is not supported"},
		{"unsupported notation", nil, func(vm *testVM) []Value {
			return []Value{UndefValue(), vm.newObject(map[string]Value{"notation": StrValue("compact")})}
		}, "RangeError", method + ": notation \"compact\" is not supported"},
		{"bigint option", nil, func(vm *testVM) []Value {
			return []Value{UndefValue(), vm.newObject(map[string]Value{"maximumFractionDigits": BigValue("2")})}
		}, "TypeError", "Conversion from 'BigInt' to 'number' is not allowed."},
		{"symbol option", nil, func(vm *testVM) []Value {
			return []Value{UndefValue(), vm.newObject(map[string]Value{"useGrouping": SymValue()})}
		}, "TypeError", "Cannot convert a symbol to a string"},
		{"null option", nil, func(vm *testVM) []Value {
			return []Value{UndefValue(), vm.newObject(map[string]Value{"minimumIntegerDigits": NullValue()})}
		}, "RangeError", "minimumIntegerDigits is out of range"},
		{"currency style without currency", nil, func(vm *testVM) []Value {
			return []Value{UndefValue(), vm.newObject(map[string]Value{"style": StrValue("currency")})}
		}, "TypeError", "currency must be a string"},
		{"opaque object option", nil, func(vm *testVM) []Value {
			return []Value{UndefValue(), vm.newObject(map[string]Value{"useGrouping": opaque(vm)})}
		}, "RangeError", "useGrouping must be either"},
		{"conversion error", func(vm *testVM) { vm.convertErr = errors.New("conversion failed") },
			func(vm *testVM) []Value {
				return []Value{UndefValue(), vm.newObject(map[string]Value{"style": StrValue("decimal")})}
			}, "", "conversion failed"},
		{"provider plain error", func(vm *testVM) { vm.locale.numberErr = errors.New("no number data") },
			func(*testVM) []Value { return nil }, "RangeError", "no number data"},
		{"provider type error", func(vm *testVM) { vm.locale.numberErr = NewTypeError("bad input") },
			func(*testVM) []Value { return nil }, "TypeError", "bad input"},
		{"provider range error", func(vm *testVM) { vm.locale.numberErr = NewRangeError("out of range") },
			func(*testVM) []Value { return nil }, "RangeError", "out of range"},
	}
	for _, tc := range cases {
		vm := newTestVM()
		vm.locale = &testLocaleProvider{}
		if tc.setup != nil {
			tc.setup(vm)
		}
		_, err := NumberToLocaleString(vm, NumericBigInt("1234"), tc.args(vm), method)
		if tc.errName == "" {
			if err == nil || !strings.Contains(err.Error(), tc.errSubstr) {
				t.Errorf("%s: err = %v, want %q", tc.name, err, tc.errSubstr)
			}
			continue
		}
		wantErr(t, tc.name, err, tc.errName, tc.errSubstr)
	}
}

// stringErrVM is a testVM whose StringOf fails for objects.
type stringErrVM struct{ *testVM }

func (vm stringErrVM) StringOf(v Value) (string, error) {
	if v.Kind == KindObj {
		return "", vm.TypeError("Cannot convert object to primitive value")
	}
	return vm.testVM.StringOf(v)
}

func TestPrimOf(t *testing.T) {
	vm := newTestVM()
	obj := vm.newObject(nil)
	cases := []struct {
		name string
		v    Value
		want *Prim
	}{
		{"undefined", UndefValue(), nil},
		{"uninitialized", UninitValue(), nil},
		{"null", NullValue(), &Prim{Kind: PrimNull}},
		{"bool", BoolValue(true), &Prim{Kind: PrimBool, Bool: true}},
		{"number", NumValue(2.5), &Prim{Kind: PrimNum, Num: 2.5}},
		{"string", StrValue("abc"), &Prim{Kind: PrimStr, Str: "abc"}},
		{"bigint", BigValue("-99"), &Prim{Kind: PrimBig, Str: "-99"}},
		{"symbol", SymValue(), &Prim{Kind: PrimSym}},
		{"object", obj, &Prim{Kind: PrimObj, Str: "[object Object]"}},
	}
	for _, tc := range cases {
		got, err := primOf(vm, tc.v)
		if err != nil {
			t.Errorf("%s: unexpected error %v", tc.name, err)
			continue
		}
		switch {
		case tc.want == nil && got != nil:
			t.Errorf("%s: got %+v, want nil", tc.name, *got)
		case tc.want != nil && (got == nil || *got != *tc.want):
			t.Errorf("%s: got %+v, want %+v", tc.name, got, *tc.want)
		}
	}
	if _, err := primOf(stringErrVM{vm}, obj); err == nil {
		t.Error("primOf did not propagate a StringOf error")
	} else {
		wantErr(t, "primOf StringOf error", err, "TypeError", "Cannot convert object to primitive value")
	}
	// The same error surfaces from NumberToLocaleString for an option that stays an object.
	evm := stringErrVM{vm}
	vm.locale = &testLocaleProvider{}
	inner := vm.newObject(nil)
	opts := vm.newObject(map[string]Value{
		"style": vm.newPrimObject(func(Hint) (Value, error) { return inner, nil }),
	})
	_, err := NumberToLocaleString(evm, NumericNumber(1), []Value{UndefValue(), opts}, "Number.prototype.toLocaleString")
	wantErr(t, "opaque option StringOf error", err, "TypeError", "Cannot convert object to primitive value")
}

func TestLocaleErrorToVM(t *testing.T) {
	vm := newTestVM()
	wantErr(t, "type", localeErrorToVM(vm, NewTypeError("t msg")), "TypeError", "t msg")
	wantErr(t, "range", localeErrorToVM(vm, NewRangeError("r msg")), "RangeError", "r msg")
}
