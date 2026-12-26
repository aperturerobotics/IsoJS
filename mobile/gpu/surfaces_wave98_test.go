package gpu

import "testing"

func BenchmarkGPUNewSurfacesAndStop(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		s := NewSurfaces()
		s.Stop()
	}
}

func BenchmarkGPUSurfacesFailuresEmpty(b *testing.B) {
	s := NewSurfaces()
	defer s.Stop()
	b.ReportAllocs()
	for b.Loop() {
		if f := s.Failures(); len(f) != 0 {
			b.Fatal(len(f))
		}
	}
}

func TestGPUSurfacesLazyInitAndFailuresWave98(t *testing.T) {
	s := NewSurfaces()
	if got := s.Failures(); got != nil {
		t.Fatalf("expected nil failures, got %v", got)
	}
	s.failMu.Lock()
	s.failed = append(s.failed, PresentFailure{Key: "canvas", Reason: "lost"})
	s.hasFailures.Store(true)
	s.failMu.Unlock()

	got := s.Failures()
	if len(got) != 1 || got[0].Key != "canvas" {
		t.Fatalf("unexpected failures: %+v", got)
	}
	if again := s.Failures(); again != nil {
		t.Fatalf("expected nil after drain, got %v", again)
	}
	s.Remove("missing")
	s.Detach("missing")
	s.Stop()
	s.Stop()
}
