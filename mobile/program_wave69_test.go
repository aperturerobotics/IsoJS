package mobile

import "testing"

func BenchmarkMobileCheckOutputLimitAndParseObj(b *testing.B) {
	lim := uint64(64)
	opts := RunOptions{MaxOutputBytes: &lim}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = checkOutputLimit(128, "of JSON", &opts)
		_, _ = parseObject("[1,2,3]", "the session's fields")
	}
}
