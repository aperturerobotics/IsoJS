package value

import (
	"math"
	"strings"
	"testing"
)

func TestValueHelpers(t *testing.T) {
	if !Undef().IsNullish() || !Null().IsNullish() {
		t.Fatal("Undef and Null should be nullish")
	}
	if BoolVal(false).IsNullish() || NumVal(0).IsNullish() {
		t.Fatal("Bool and Num should not be nullish")
	}
	if NumVal(3.5).AsNum() != 3.5 {
		t.Fatal("AsNum failed on Num")
	}
	if !math.IsNaN(StrVal(1).AsNum()) {
		t.Fatal("AsNum should return NaN for non-Num")
	}
	if id, ok := ObjVal(42).AsObj(); !ok || id != 42 {
		t.Fatalf("AsObj failed: %d, %v", id, ok)
	}
	if _, ok := Undef().AsObj(); ok {
		t.Fatal("AsObj should return false for non-Obj")
	}
}

func TestNumberFormatting(t *testing.T) {
	cases := []struct {
		x    float64
		want string
	}{
		{math.NaN(), "NaN"},
		{0, "0"},
		{math.Copysign(0, -1), "0"},
		{math.Inf(1), "Infinity"},
		{math.Inf(-1), "-Infinity"},
		{float64(0.1) + float64(0.2), "0.30000000000000004"},
		{1e21, "1e+21"},
		{1.5e-7, "1.5e-7"},
		{123456789012.0, "123456789012"},
		{-1e-7, "-1e-7"},
		{0.000001, "0.000001"},
		{1e20, "100000000000000000000"},
		{-42, "-42"},
	}
	for _, tc := range cases {
		if got := NumToString(tc.x); got != tc.want {
			t.Errorf("NumToString(%v) = %q, want %q", tc.x, got, tc.want)
		}
	}

	fixedCases := []struct {
		x      float64
		digits int
		want   string
	}{
		{1.23456, 2, "1.23"},
		{2.5, 0, "3"},
		{1.005, 2, "1.00"},
		{math.NaN(), 2, "NaN"},
		{math.Inf(-1), 2, "-Infinity"},
		{-0.0001, 2, "0.00"},
	}
	for _, tc := range fixedCases {
		if got := NumToFixed(tc.x, tc.digits); got != tc.want {
			t.Errorf("NumToFixed(%v, %d) = %q, want %q", tc.x, tc.digits, got, tc.want)
		}
	}
}

func TestFixedFastMatchesExact(t *testing.T) {
	state := uint64(0x9e3779b97f4a7c15)
	next := func() uint64 {
		state ^= state << 13
		state ^= state >> 7
		state ^= state << 17
		return state
	}
	checked := 0
	check := func(x float64) {
		for digits := 0; digits <= 20; digits++ {
			if fast, ok := fixedFast(x, digits); ok {
				exact := fixedExact(x, digits)
				if fast != exact {
					t.Fatalf("fixedFast(%e, %d) = %q != fixedExact %q", x, digits, fast, exact)
				}
				checked++
			}
		}
	}
	for _, x := range []float64{
		0.0, math.Copysign(0, -1), 0.5, 1.5, 2.5, 1.005, 1.45, 8.345,
		0.000001, 1e21, 123.456, -1.5, -0.0001, 1e-7,
	} {
		check(x)
	}
	divisors := [7]float64{1, 10, 100, 1e3, 1e4, 1e5, 1e6}
	for i := 0; i < 4000; i++ {
		r := next()
		dec := float64(r%2_000_000_000) / divisors[(r>>40)%7]
		check(dec)
		check(-dec)
		check(dec + 0.5)
		anyVal := math.Float64frombits(next())
		if !math.IsNaN(anyVal) && !math.IsInf(anyVal, 0) {
			check(anyVal)
		}
		check(float64(next()%1_000_000) / 1e9)
	}
	if checked < 100_000 {
		t.Fatalf("expected > 100000 fast-path cases, got %d", checked)
	}
}

func TestStringToNumber(t *testing.T) {
	if got := StrToNum(" 3.5 "); got != 3.5 {
		t.Fatalf("StrToNum(\" 3.5 \") = %v", got)
	}
	if !math.IsNaN(StrToNum("x")) {
		t.Fatal("StrToNum(\"x\") should be NaN")
	}
	if !math.IsNaN(StrToNum("inf")) {
		t.Fatal("StrToNum(\"inf\") should be NaN")
	}
	if got := StrToNum(""); got != 0 {
		t.Fatalf("StrToNum(\"\") = %v", got)
	}
	if got := StrToNum("0x1f"); got != 31 {
		t.Fatalf("StrToNum(\"0x1f\") = %v", got)
	}
	if got := StrToNum("0o10"); got != 8 {
		t.Fatalf("StrToNum(\"0o10\") = %v", got)
	}
	if got := StrToNum("0b101"); got != 5 {
		t.Fatalf("StrToNum(\"0b101\") = %v", got)
	}
	if got := StrToNum("-Infinity"); !math.IsInf(got, -1) {
		t.Fatalf("StrToNum(\"-Infinity\") = %v", got)
	}
	if got := ParseFloatPrefix("2.5e1x"); got != 25 {
		t.Fatalf("ParseFloatPrefix(\"2.5e1x\") = %v", got)
	}
	if got := ParseFloatPrefix("  -Infinityabc"); !math.IsInf(got, -1) {
		t.Fatalf("ParseFloatPrefix(\"-Infinityabc\") = %v", got)
	}
	if !math.IsNaN(StrToNum("\u180e")) {
		t.Fatal("U+180E is not JS whitespace")
	}
	if !math.IsNaN(StrToNum("1\u180e")) {
		t.Fatal("trailing U+180E should fail")
	}
}

func TestToInt32FastMatchesSlow(t *testing.T) {
	cases := []float64{
		0, math.Copysign(0, -1), math.Float64frombits(1), math.Float64frombits(0x8000_0000_0000_0001),
		math.SmallestNonzeroFloat64, -math.SmallestNonzeroFloat64,
		0.1, -0.1, 0.5, -0.5, 0.9, -0.9, 1, -1, 1.5, -1.5,
		float64(math.MaxInt32 - 1), float64(math.MaxInt32), float64(math.MaxInt32) + 1,
		float64(math.MinInt32), float64(math.MinInt32) - 1,
		float64(uint32(0x80000000)), float64(uint32(0xdeadbeef)), float64(uint32(0xffffffff)),
		4_294_967_295, 4_294_967_296, -4_294_967_296,
		9_007_199_254_740_991, 9_007_199_254_740_992, -9_007_199_254_740_992,
		math.Inf(1), math.Inf(-1), math.NaN(),
	}
	for _, x := range cases {
		if got, want := ToInt32(x), toInt32Slow(x); got != want {
			t.Fatalf("ToInt32(%v) = %d, want %d", x, got, want)
		}
	}
	s := uint64(0x9e37_79b9_7f4a_7c15)
	for i := 0; i < 25_000; i++ {
		s ^= s << 13
		s ^= s >> 7
		s ^= s << 17
		raw := math.Float64frombits(s)
		if got, want := ToInt32(raw), toInt32Slow(raw); got != want {
			t.Fatalf("ToInt32(raw %v) = %d, want %d", raw, got, want)
		}
		signed := float64(int64(s)>>10) + float64(s&0xff)/256.0
		if got, want := ToInt32(signed), toInt32Slow(signed); got != want {
			t.Fatalf("ToInt32(signed %v) = %d, want %d", signed, got, want)
		}
	}
	if ToUint32(-1) != 0xffffffff {
		t.Fatalf("ToUint32(-1) = %#x", ToUint32(-1))
	}
	if ToInteger(math.NaN()) != 0 || ToInteger(-3.9) != -3 {
		t.Fatal("ToInteger failed")
	}
}

func TestIndexOfKey(t *testing.T) {
	if idx, ok := IndexOfKey("0"); !ok || idx != 0 {
		t.Fatalf("IndexOfKey(\"0\") = %d, %v", idx, ok)
	}
	if idx, ok := IndexOfKey("17"); !ok || idx != 17 {
		t.Fatalf("IndexOfKey(\"17\") = %d, %v", idx, ok)
	}
	if _, ok := IndexOfKey("01"); ok {
		t.Fatal("leading zero should be rejected")
	}
	if _, ok := IndexOfKey("4294967295"); ok {
		t.Fatal("2^32 - 1 is not a canonical array index")
	}
	if idx, ok := IndexOfKey("4294967294"); !ok || idx != 4294967294 {
		t.Fatalf("2^32 - 2 should be valid, got %d, %v", idx, ok)
	}
}

func TestSlotPackingRoundTrips(t *testing.T) {
	values := []Value{
		NumVal(math.Copysign(0, -1)),
		NumVal(math.Inf(-1)),
		NumVal(1.5),
		StrVal(7),
		ObjVal(math.MaxUint32),
		SymVal(1),
		BigVal(3),
		BoolVal(true),
		BoolVal(false),
		Undef(),
		Null(),
		Uninit(),
	}
	for _, v := range values {
		got := Pack(v).Get()
		if got.String() != v.String() {
			t.Fatalf("Pack(%s).Get() = %s", v, got)
		}
	}

	// Verify NaN canonicalization and tagged slot accessors.
	nanSlot := Pack(NumVal(math.Float64frombits(0xffff_0000_0000_0001)))
	if !nanSlot.IsNum() || !math.IsNaN(nanSlot.Get().AsNum()) {
		t.Fatal("non-canonical NaN should pack to canonical NaN number")
	}
	if !Pack(StrVal(9)).IsStr() || Pack(StrVal(9)).Payload() != 9 {
		t.Fatal("IsStr/Payload failed")
	}
	if id, ok := Pack(ObjVal(11)).Obj(); !ok || id != 11 {
		t.Fatal("Slot.Obj failed")
	}
	if SlotIndex(5).F() != 5 || SlotFinite(2.5).F() != 2.5 {
		t.Fatal("SlotIndex/SlotFinite failed")
	}
	var b strings.Builder
	WriteInt(&b, -12345)
	if b.String() != "-12345" {
		t.Fatalf("WriteInt(-12345) = %q", b.String())
	}
	if _, ok := Pack(StrVal(1)).Obj(); ok {
		t.Fatal("non-object Slot.Obj should return false")
	}
}

func TestValueFormattingAndParsingEdgeCases(t *testing.T) {
	// WriteNum / NumToString decimal with fractional part (0 < n <= 21) and tie cases.
	if got := NumToString(123.456); got != "123.456" {
		t.Fatalf("NumToString(123.456) = %q", got)
	}

	// ShortestDigits tie-breaking with exact halfway binary floats.
	for _, x := range []float64{1e23, 1.5, 2.5, 3.5, 0.25, 0.125, math.SmallestNonzeroFloat64, 1.0000000000000002, 1e-6, 1e-7} {
		d, exp := ShortestDigits(x)
		if d == "" {
			t.Fatalf("ShortestDigits(%v) returned empty digits (exp=%d)", x, exp)
		}
		if s := NumToString(x); s == "" {
			t.Fatalf("NumToString(%v) returned empty", x)
		}
	}

	// NumToFixed exact fallback (large digits > 15 and large magnitudes).
	if got := NumToFixed(1.5, 20); got != "1.50000000000000000000" {
		t.Fatalf("NumToFixed(1.5, 20) = %q", got)
	}
	if got := NumToFixed(1.25, 100); !strings.HasPrefix(got, "1.250000") || len(got) != 102 {
		t.Fatalf("NumToFixed(1.25, 100) unexpected: len=%d %q", len(got), got)
	}

	// StrToNum edge cases: unary +, invalid radix digits, uppercase hex, bad exponents, overflow.
	if got := StrToNum("+42"); got != 42 {
		t.Fatalf("StrToNum(+42) = %v", got)
	}
	if got := StrToNum("0xFF"); got != 255 {
		t.Fatalf("StrToNum(0xFF) = %v", got)
	}
	if got := StrToNum("0x1a"); got != 26 {
		t.Fatalf("StrToNum(0x1a) = %v", got)
	}
	for _, bad := range []string{"0xGG", "0b2", "0o9", "1e+", "1e", "1.2.3", "1e999x", "abc", "."} {
		if !math.IsNaN(StrToNum(bad)) {
			t.Fatalf("StrToNum(%q) expected NaN", bad)
		}
	}
	if !math.IsInf(StrToNum("1e400"), 1) {
		t.Fatalf("StrToNum(1e400) expected +Inf")
	}

	// ParseFloatPrefix edge cases: +, -, signed exponents, overflow, non-numeric.
	if got := ParseFloatPrefix("+3.5e+2xyz"); got != 350 {
		t.Fatalf("ParseFloatPrefix(+3.5e+2xyz) = %v", got)
	}
	if got := ParseFloatPrefix("1e-2abc"); got != 0.01 {
		t.Fatalf("ParseFloatPrefix(1e-2abc) = %v", got)
	}
	if !math.IsInf(ParseFloatPrefix("1e400foo"), 1) {
		t.Fatalf("ParseFloatPrefix(1e400foo) expected +Inf")
	}
	if !math.IsNaN(ParseFloatPrefix("   ")) || !math.IsNaN(ParseFloatPrefix(".")) || !math.IsNaN(ParseFloatPrefix("e5")) {
		t.Fatal("expected NaN for invalid ParseFloatPrefix inputs")
	}

	// IndexOfKey non-digit character rejection.
	if _, ok := IndexOfKey("12a"); ok {
		t.Fatal("IndexOfKey(12a) should be false")
	}
}
