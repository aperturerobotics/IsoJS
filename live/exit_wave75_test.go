package live

import "testing"

func BenchmarkLiveExitAndKindString(b *testing.B) {
	e := LiveExit{Kind: LiveExitFailed, Detail: "budget exceeded"}
	u := LiveExitKind(99)
	b.ReportAllocs()
	b.ResetTimer()
	var sink string
	for i := 0; i < b.N; i++ {
		sink = e.String()
		sink = u.String()
	}
	_ = sink
}
