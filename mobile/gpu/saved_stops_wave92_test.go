package gpu

import (
	"strconv"
	"testing"
)

func BenchmarkSavedStopsClone32(b *testing.B) {
	s := SavedStops{
		Canvases: make(map[string]SavedStop, 32),
	}
	for i := range 32 {
		s.Canvases["canvas_"+strconv.Itoa(i)] = SavedStop{Kind: GpuErrorProgram, Message: "err"}
	}
	b.ReportAllocs()
	for b.Loop() {
		cp := s.Clone()
		if len(cp.Canvases) != 32 {
			b.Fatal("bad clone")
		}
	}
}
