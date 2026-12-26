package web

import (
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

func BenchmarkNewHeadersBoundary(b *testing.B) {
	m := vm.NewDefault()
	Setup(m)
	in := []Pair{
		{Name: "content-type", Value: "  application/json  "},
		{Name: "X-Request-Id", Value: "abc-123"},
		{Name: "cache-control", Value: "no-cache"},
		{Name: "authorization", Value: "Bearer tok_123456"},
	}
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		if i&1023 == 1023 {
			b.StopTimer()
			m = vm.NewDefault()
			Setup(m)
			b.StartTimer()
		}
		v := NewHeaders(m, in)
		if v.Kind != vm.KindObj {
			b.Fatal("expected obj")
		}
	}
}

func TestNewHeadersBoundaryWave104(t *testing.T) {
	m := vm.NewDefault()
	Setup(m)
	h := NewHeaders(m, []Pair{
		{Name: "Content-Type", Value: " \ttext/plain\r\n "},
		{Name: "x-lower", Value: "ok"},
	})
	entries, ok := HeadersEntries(m, h.Obj())
	if !ok || len(entries) != 2 {
		t.Fatalf("entries = (%+v, %v)", entries, ok)
	}
	if entries[0] != (Pair{Name: "content-type", Value: "text/plain"}) ||
		entries[1] != (Pair{Name: "x-lower", Value: "ok"}) {
		t.Fatalf("unexpected entries: %+v", entries)
	}
}
