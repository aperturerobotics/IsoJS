package cldr

import "testing"

func BenchmarkCLDRGregorianFromFixed(b *testing.B) {
	rds := []int64{739251, 738886, 739000, 719163, 730120, 739616}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		var sum int64
		for _, rd := range rds {
			y, m, d, doy := gregorianFromFixed(rd)
			sum += y + int64(m+d+doy)
		}
		if sum == 0 {
			b.Fatal("zero")
		}
	}
}

func TestWave60GregorianFromFixedExhaustive400Years(t *testing.T) {
	// Verify every day across a full 400-year Gregorian cycle (years -100..300) round-trips.
	start := fixedFromGregorian(-100, 1, 1)
	end := fixedFromGregorian(300, 1, 1)
	for rd := start; rd < end; rd++ {
		y, m, d, doy := gregorianFromFixed(rd)
		if got := fixedFromGregorian(y, m, d); got != rd {
			t.Fatalf("rd %d -> (%d,%d,%d) -> rd %d", rd, y, m, d, got)
		}
		if wantDOY := int(rd - gregorianDayBeforeYear(y)); doy != wantDOY {
			t.Fatalf("rd %d doy = %d, want %d", rd, doy, wantDOY)
		}
	}
}
