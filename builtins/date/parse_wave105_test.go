package date

import (
	"math"
	"testing"
)

func BenchmarkDateParseLegacyRFC2822(b *testing.B) {
	s := "Wed, 26 Dec 2026 12:34:56 GMT"
	b.ReportAllocs()
	for b.Loop() {
		t := Parse(s, nil)
		if math.IsNaN(t) {
			b.Fatal("NaN")
		}
	}
}

func BenchmarkDateParseLegacyComment(b *testing.B) {
	s := "December 26, 2026 12:34:56 UTC (Coordinated Universal Time)"
	b.ReportAllocs()
	for b.Loop() {
		t := Parse(s, nil)
		if math.IsNaN(t) {
			b.Fatal("NaN")
		}
	}
}

func BenchmarkWellFormedType(b *testing.B) {
	vals := []string{"latn", "arabext", "hansfin", "abc-def-1234", "bad-x"}
	b.ReportAllocs()
	for b.Loop() {
		ok := 0
		for _, v := range vals {
			if wellFormedType(v) {
				ok++
			}
		}
		if ok != 4 {
			b.Fatal(ok)
		}
	}
}

func TestLegacyDateParseAndWellFormedTypeWave105(t *testing.T) {
	t1 := Parse("Wed, 26 Dec 2026 12:34:56 GMT", nil)
	t2 := Parse("2026-12-26T12:34:56.000Z", nil)
	if math.IsNaN(t1) || t1 != t2 {
		t.Fatalf("RFC2822 %v != ISO %v", t1, t2)
	}
	t3 := Parse("Dec. 26, 2026 12:34:56 UTC (nested (comment))", nil)
	if t3 != t2 {
		t.Fatalf("comment date %v != ISO %v", t3, t2)
	}
	toks, ok := tokenizeLegacy("99999999999999999999999999")
	if !ok || len(toks) != 1 || toks[0].num != math.MaxInt64 {
		t.Fatalf("overflow token = (%+v, %v)", toks, ok)
	}
	if !wellFormedType("latn") || !wellFormedType("abc-def-1234") || wellFormedType("ab") || wellFormedType("abc-") {
		t.Fatal("wellFormedType mismatch")
	}
}
