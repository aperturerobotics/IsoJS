package gpu

import "testing"

func BenchmarkSurfaceManagerStats(b *testing.B) {
	m := NewSurfaceManager()
	m.RecordPresent(12.5)
	b.ReportAllocs()
	for b.Loop() {
		if st := m.Stats(); st.Presents != 1 {
			b.Fatal("unexpected stats")
		}
	}
}
