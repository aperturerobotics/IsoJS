package numfmt

import (
	"math"
	"testing"
)

func TestToExponentialAndToPrecision(t *testing.T) {
	// Verify ToExponential for zero, negative zero, shortest, and fixed fractions.
	if got := ToExponential(0, -1); got != "0e+0" {
		t.Fatalf("got %q", got)
	}
	if got := ToExponential(math.Copysign(0, -1), 2); got != "0.00e+0" {
		t.Fatalf("got %q", got)
	}
	if got := ToExponential(123.456, 2); got != "1.23e+2" {
		t.Fatalf("got %q", got)
	}
	if got := ToExponential(-0.0045, -1); got != "-4.5e-3" {
		t.Fatalf("got %q", got)
	}

	// Verify ToPrecision fixed vs exponential cutoff at e < -6 and e >= p.
	if got := ToPrecision(123.456, 5); got != "123.46" {
		t.Fatalf("got %q", got)
	}
	if got := ToPrecision(123.456, 2); got != "1.2e+2" {
		t.Fatalf("got %q", got)
	}
	if got := ToPrecision(0.000001, 2); got != "0.0000010" {
		t.Fatalf("got %q", got)
	}
	if got := ToPrecision(0.0000001, 2); got != "1.0e-7" {
		t.Fatalf("got %q", got)
	}
}

func TestToRadix(t *testing.T) {
	// Verify special values, integers, fractions, and large integers beyond 2^53.
	if got := ToRadix(math.NaN(), 16); got != "NaN" {
		t.Fatalf("got %q", got)
	}
	if got := ToRadix(math.Inf(-1), 2); got != "-Infinity" {
		t.Fatalf("got %q", got)
	}
	if got := ToRadix(255, 16); got != "ff" {
		t.Fatalf("got %q", got)
	}
	if got := ToRadix(-0.5, 2); got != "-0.1" {
		t.Fatalf("got %q", got)
	}
	if got := ToRadix(0.1, 16); got != "0.1999999999999a" {
		t.Fatalf("got %q", got)
	}
	if got := ToRadix(math.Ldexp(1, 60), 16); got != "1000000000000000" {
		t.Fatalf("got %q", got)
	}
}

func TestF16Round(t *testing.T) {
	// Verify special values, subnormals, ties-to-even, and overflow at 65520.
	if !math.IsNaN(F16Round(math.NaN())) {
		t.Fatal("expected NaN")
	}
	if !math.Signbit(F16Round(math.Copysign(0, -1))) {
		t.Fatal("expected -0 preserved")
	}
	if got := F16Round(1.337); got != 1.3369140625 {
		t.Fatalf("got %v", got)
	}
	if !math.IsInf(F16Round(65520), 1) || !math.IsInf(F16Round(-65520), -1) {
		t.Fatal("expected +/-Inf at overflow boundary")
	}
	if got := F16Round(65519); got != 65504 {
		t.Fatalf("expected 65504, got %v", got)
	}
	if got := F16Round(math.Ldexp(1, -25)); got != 0 {
		t.Fatalf("expected ties-to-even subnormal underflow to 0, got %v", got)
	}
}

func TestSumPrecise(t *testing.T) {
	// Empty slice returns -0; catastrophic cancellation preserves exact remainder.
	empty := SumPrecise(nil)
	if empty != 0 || !math.Signbit(empty) {
		t.Fatalf("expected -0 for empty sum, got %v", empty)
	}
	if got := SumPrecise([]float64{1e20, 0.1, -1e20}); got != 0.1 {
		t.Fatalf("expected 0.1 after cancellation, got %v", got)
	}
	negZero := math.Copysign(0, -1)
	if got := SumPrecise([]float64{negZero, negZero}); got != 0 || !math.Signbit(got) {
		t.Fatalf("expected -0 for negative zeros, got %v", got)
	}
	if got := SumPrecise([]float64{negZero, 0.0}); got != 0 || math.Signbit(got) {
		t.Fatalf("expected +0 when any +0 present, got %v", got)
	}
	if !math.IsNaN(SumPrecise([]float64{math.Inf(1), math.Inf(-1)})) {
		t.Fatal("expected NaN for +Inf + -Inf")
	}
}

func TestNumFmtEdgeCases(t *testing.T) {
	// Exercise ToPrecision negative zero, integer precision, and ToRadix rounding/subnormals.
	if got := ToPrecision(math.Copysign(0, -1), 3); got != "0.00" {
		t.Fatalf("ToPrecision(-0, 3) = %q", got)
	}
	if got := ToRadix(math.Copysign(0, -1), 16); got != "0" {
		t.Fatalf("ToRadix(-0, 16) = %q", got)
	}
	if got := ToRadix(0.9999999999999999, 16); got != "0.fffffffffffff8" {
		t.Fatalf("ToRadix(1-ulp, 16) = %q", got)
	}
	if got := ToRadix(math.SmallestNonzeroFloat64, 16); got == "" {
		t.Fatal("expected non-empty subnormal ToRadix")
	}
	if got := ToRadix(35, 36); got != "z" {
		t.Fatalf("ToRadix(35, 36) = %q", got)
	}

	// Exercise SumPrecise negative sums, overflow, subnormals, and Inf/NaN cancellation.
	if got := SumPrecise([]float64{-1e20, -1, 1e20, -2.5}); got != math.Nextafter(-3.5, math.Inf(-1)) {
		t.Fatalf("SumPrecise negative = %v", got)
	}
	if got := SumPrecise([]float64{-1e20, -1, 1e20, -2.5, -1e-30}); got != -3.5 {
		t.Fatalf("SumPrecise negative with tail = %v", got)
	}
	if got := SumPrecise([]float64{math.MaxFloat64, math.MaxFloat64}); !math.IsInf(got, 1) {
		t.Fatalf("SumPrecise overflow = %v", got)
	}
	if got := SumPrecise([]float64{-math.MaxFloat64, -math.MaxFloat64}); !math.IsInf(got, -1) {
		t.Fatalf("SumPrecise neg overflow = %v", got)
	}
	if got := SumPrecise([]float64{math.Inf(1), math.Inf(-1)}); !math.IsNaN(got) {
		t.Fatalf("SumPrecise +Inf + -Inf = %v", got)
	}
	if got := SumPrecise([]float64{math.SmallestNonzeroFloat64, math.SmallestNonzeroFloat64}); got != 2*math.SmallestNonzeroFloat64 {
		t.Fatalf("SumPrecise subnormal = %v", got)
	}
	if got := SumPrecise([]float64{1e-308, -1e-308}); got != 0 || math.Signbit(got) {
		t.Fatalf("SumPrecise exact zero = %v (signbit=%v)", got, math.Signbit(got))
	}
}
