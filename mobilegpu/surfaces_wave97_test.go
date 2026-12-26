package mobilegpu

import "testing"

func BenchmarkNewSurfacesAndStop(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		s := NewSurfaces(nil)
		s.Stop()
	}
}

func BenchmarkSurfacesFailuresEmpty(b *testing.B) {
	s := NewSurfaces(nil)
	defer s.Stop()
	b.ReportAllocs()
	for b.Loop() {
		if f := s.Failures(); len(f) != 0 {
			b.Fatal(len(f))
		}
	}
}

func TestSurfacesLazyInitAndFailuresWave97(t *testing.T) {
	s := NewSurfaces(nil)
	if got := s.Failures(); got != nil {
		t.Fatalf("expected nil failures, got %v", got)
	}
	s.failedMu.Lock()
	s.failed = append(s.failed, PresentFailure{Key: "main", Reason: "lost"})
	s.hasFailures.Store(true)
	s.failedMu.Unlock()

	got := s.Failures()
	if len(got) != 1 || got[0].Key != "main" {
		t.Fatalf("unexpected failures: %+v", got)
	}
	if again := s.Failures(); again != nil {
		t.Fatalf("expected nil after drain, got %v", again)
	}
	s.Clear()
	s.Detach("missing")
	s.Stop()
}
