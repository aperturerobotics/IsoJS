package collector

import "testing"

func BenchmarkCollectorParseArrayIndexNames(b *testing.B) {
	names := []string{"length", "prototype", "toString", "valueOf", "0", "42", "4294967294", "01", "fooBar"}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		var sum uint32
		for _, s := range names {
			sum += parseArrayIndex(s)
		}
		if sum == 0 {
			b.Fatal("zero")
		}
	}
}
