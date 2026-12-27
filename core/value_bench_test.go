package core

import (
	"bytes"
	"testing"
)

func BenchmarkWriteJSONNumber(b *testing.B) {
	nums := []float64{0, 42, 123456789, -987654321, 3.14159265, 0.000125, 1e22, -1.5e-7, 100000.0}
	var buf bytes.Buffer
	buf.Grow(256)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		buf.Reset()
		for _, n := range nums {
			writeJSONNumber(&buf, n)
			buf.WriteByte(',')
		}
	}
}

func TestWriteJSONNumberFormats(t *testing.T) {
	cases := []struct {
		n    float64
		want string
	}{
		{0, "0"},
		{42, "42"},
		{-987654321, "-987654321"},
		{3.14, "3.14"},
		{0.000125, "0.000125"},
		{1e22, "1e+22"},
		{-1.5e-7, "-1.5e-7"},
	}
	var buf bytes.Buffer
	for _, tc := range cases {
		buf.Reset()
		writeJSONNumber(&buf, tc.n)
		if got := buf.String(); got != tc.want {
			t.Fatalf("writeJSONNumber(%g) = %q, want %q", tc.n, got, tc.want)
		}
	}
}
