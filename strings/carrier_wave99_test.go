package strings

import "testing"

func BenchmarkFromUnitsASCII128(b *testing.B) {
	units := make([]uint16, 128)
	for i := range units {
		units[i] = uint16('a' + (i % 26))
	}
	b.ReportAllocs()
	for b.Loop() {
		s := FromUnits(units)
		if len(s) != 128 {
			b.Fatal(len(s))
		}
	}
}

func BenchmarkUnitsOfASCII128(b *testing.B) {
	raw := make([]byte, 128)
	for i := range raw {
		raw[i] = byte('a' + (i % 26))
	}
	text := string(raw)
	b.ReportAllocs()
	for b.Loop() {
		u := UnitsOf(text)
		if len(u) != 128 {
			b.Fatal(len(u))
		}
	}
}

func TestFromUnitsAndUnitsOfWave99(t *testing.T) {
	ascii := []uint16{'h', 'e', 'l', 'l', 'o'}
	s := FromUnits(ascii)
	if s != "hello" {
		t.Fatalf("got %q", s)
	}
	u := UnitsOf(s)
	if len(u) != len(ascii) {
		t.Fatalf("len %d", len(u))
	}
	for i := range ascii {
		if u[i] != ascii[i] {
			t.Fatalf("[%d] got %d, want %d", i, u[i], ascii[i])
		}
	}
	// Surrogate pair + lone surrogate round-trip.
	mixed := []uint16{'A', 0xD83D, 0xDE80, 0xD800, 'Z'}
	ms := FromUnits(mixed)
	mu := UnitsOf(ms)
	if len(mu) != len(mixed) {
		t.Fatalf("mixed len %d != %d", len(mu), len(mixed))
	}
	for i := range mixed {
		if mu[i] != mixed[i] {
			t.Fatalf("mixed[%d] got %#x, want %#x", i, mu[i], mixed[i])
		}
	}
}
