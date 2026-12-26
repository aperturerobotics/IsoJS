package compiler

import "testing"

func BenchmarkStrictReservedLookup(b *testing.B) {
	names := []string{
		"x", "foo", "value", "index", "result", "length",
		"let", "yield", "static", "public", "private", "package",
		"protected", "interface", "implements", "identifierName",
	}
	b.ReportAllocs()
	var sink int
	for i := 0; i < b.N; i++ {
		for _, name := range names {
			if isStrictReserved(name) {
				sink++
			}
		}
	}
	if sink == 0 {
		b.Fatal("unexpected")
	}
}

func TestIsStrictReservedWave109(t *testing.T) {
	reserved := []string{
		"implements", "interface", "let", "package", "private",
		"protected", "public", "static", "yield",
	}
	for _, w := range reserved {
		if !isStrictReserved(w) {
			t.Fatalf("isStrictReserved(%q) = false, want true", w)
		}
	}
	for _, w := range []string{"", "a", "ab", "eval", "arguments", "enum", "await", "const", "implements2"} {
		if isStrictReserved(w) {
			t.Fatalf("isStrictReserved(%q) = true, want false", w)
		}
	}
}
