package sessions

import "testing"

func BenchmarkSessionsNumToStringIntegers(b *testing.B) {
	nums := []float64{0, 1, 7, 42, 1024, -99999, 500000}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		for _, n := range nums {
			if NumToString(n) == "" {
				b.Fatal("empty")
			}
		}
	}
}

func TestWave54NumToStringBoundary(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0, "0"},
		{-0.0, "0"},
		{42, "42"},
		{-999999, "-999999"},
		{999999, "999999"},
		{1000000, "1e+06"},
		{-1000000, "-1e+06"},
		{1.5, "1.5"},
	}
	for _, tc := range cases {
		if got := NumToString(tc.in); got != tc.want {
			t.Fatalf("NumToString(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
