package snapshot

import "testing"

func BenchmarkSnapshotErrorFormatting(b *testing.B) {
	d := &Diagnostic{Kind: DiagnosticKind("ParseError"), Message: "unexpected token"}
	r := &Refusal{Kind: RefusalRunning, Running: make([]RunningCall, 3)}
	b.ReportAllocs()
	b.ResetTimer()
	var sink string
	for i := 0; i < b.N; i++ {
		sink = d.Error()
		sink = r.Error()
	}
	_ = sink
}
