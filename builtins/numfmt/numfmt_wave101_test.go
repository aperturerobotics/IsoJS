package numfmt

import "testing"

func BenchmarkToExponentialShortest(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		s := ToExponential(12345.6789, -1)
		if len(s) == 0 {
			b.Fatal("empty")
		}
	}
}

func BenchmarkToExponentialZero(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		s := ToExponential(0, 6)
		if len(s) == 0 {
			b.Fatal("empty")
		}
	}
}

func BenchmarkToPrecisionFixed(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		s := ToPrecision(123.456789, 6)
		if len(s) == 0 {
			b.Fatal("empty")
		}
	}
}

func TestNumFmtWave101(t *testing.T) {
	if got := ToExponential(12345.6789, -1); got != "1.23456789e+4" {
		t.Fatalf("ToExponential shortest = %q", got)
	}
	if got := ToExponential(0, 4); got != "0.0000e+0" {
		t.Fatalf("ToExponential zero = %q", got)
	}
	if got := ToExponential(-0.00456, 2); got != "-4.56e-3" {
		t.Fatalf("ToExponential neg = %q", got)
	}
	if got := ToPrecision(123.456789, 6); got != "123.457" {
		t.Fatalf("ToPrecision fixed = %q", got)
	}
	if got := ToPrecision(0.0001234, 3); got != "0.000123" {
		t.Fatalf("ToPrecision small = %q", got)
	}
	if got := ToPrecision(0, 4); got != "0.000" {
		t.Fatalf("ToPrecision zero = %q", got)
	}
}
