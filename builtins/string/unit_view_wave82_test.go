package strbuiltin

import (
	"strings"
	"testing"
)

func BenchmarkUnitViewRfindNonASCII(b *testing.B) {
	hay := "αβγδεζηθικλμνξοπρστυφχψω" + strings.Repeat("αβγδεζηθ", 24) + "targetΩ" + strings.Repeat("αβγδεζηθ", 4)
	u := unitView{s: hay}
	needle := "targetΩ"
	from := len(hay)
	b.ReportAllocs()
	for b.Loop() {
		if idx := u.rfind(needle, from); idx < 0 {
			b.Fatal("expected match")
		}
	}
}
