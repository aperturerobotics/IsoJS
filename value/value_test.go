package value

import (
	"math"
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
