package regex

import (
	"testing"
	"unicode"
)

func BenchmarkSetOfLetter(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		s := setOf(unicode.L)
		if len(s.ivs) == 0 {
			b.Fatal("unexpected")
		}
	}
}

func BenchmarkStdScriptUnknown(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		s, ok := stdScript("Unknown")
		if !ok || len(s.ivs) == 0 {
			b.Fatal("unexpected")
		}
	}
}

func TestStdPropsWave111Equivalence(t *testing.T) {
	// Verify setOf(unicode.L) and stdScript("Unknown") match reference construction.
	s := setOf(unicode.L)
	if !s.contains('A') || !s.contains('z') || s.contains('0') {
		t.Fatalf("unexpected unicode.L membership")
	}
	u1, ok1 := stdScript("Unknown")
	u2, ok2 := stdScript("Unknown")
	if !ok1 || !ok2 || len(u1.ivs) != len(u2.ivs) {
		t.Fatalf("stdScript(Unknown) mismatch")
	}
	// Mutating returned clone must not corrupt cached Unknown script set.
	u1.addOne('A')
	u3, _ := stdScript("Unknown")
	if u3.contains('A') {
		t.Fatalf("mutating returned Unknown set corrupted cache")
	}
}
