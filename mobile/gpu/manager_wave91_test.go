package gpu

import "testing"

func BenchmarkManagerReadyUnavailable(b *testing.B) {
	m := NewManager(nil)
	m.state = stateUnavailable
	m.unavailable = "no gpu adapter"
	b.ReportAllocs()
	for b.Loop() {
		_, err, ok := m.Ready()
		if !ok || err == nil {
			b.Fatal("expected unavailable error")
		}
	}
}
