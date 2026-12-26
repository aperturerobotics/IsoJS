package syntax

import "testing"

func BenchmarkParseTemplateLiterals(b *testing.B) {
	src := "const s = \x60hello $" + "{name}, count=$" + "{n}\x60;"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		prog, err := Parse(src, ParseOptions{})
		if err != nil || prog == nil {
			b.Fatalf("parse failed: %v", err)
		}
	}
}
