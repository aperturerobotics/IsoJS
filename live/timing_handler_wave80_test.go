package live

import (
	"io"
	"testing"
)

func BenchmarkTimingHandlerLogs(b *testing.B) {
	h, _ := NewTimingHandler(1, nil, io.Discard)
	exit := LiveExit{Kind: LiveExitFailed, Detail: "script threw TypeError"}
	b.ReportAllocs()
	for b.Loop() {
		h.OnWarning("slow frame budget exceeded")
		h.OnExit(exit)
	}
}
