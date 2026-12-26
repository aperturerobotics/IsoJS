package builtins

import (
	"math"
	"testing"
)

func TestHypotSliceWave85(t *testing.T) {
	if got := hypotSlice([]float64{math.NaN(), math.Inf(-1)}); !math.IsInf(got, 1) {
		t.Fatalf("Inf must beat NaN, got %v", got)
	}
	if got := hypotSlice([]float64{3, 4}); got != 5 {
		t.Fatalf("hypot(3,4) = %v, want 5", got)
	}
	if got := hypotSlice([]float64{1, math.NaN(), 2, 3}); !math.IsNaN(got) {
		t.Fatalf("expected NaN, got %v", got)
	}
	if got := hypotSlice([]float64{1, 2, 2, 4}); math.Abs(got-5) > 1e-12 {
		t.Fatalf("hypot(1,2,2,4) = %v, want 5", got)
	}
}

func BenchmarkHypotSlice8(b *testing.B) {
	xs := []float64{1.5, -2.25, 3.75, 4.125, -5.5, 6.25, 7.5, -8.125}
	b.ReportAllocs()
	for b.Loop() {
		_ = hypotSlice(xs)
	}
}
