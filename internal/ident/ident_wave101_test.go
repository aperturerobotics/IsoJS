package ident

import "testing"

func BenchmarkIdentASCII(b *testing.B) {
	s := "myIdentifier_123$fooBarBaz99"
	b.ReportAllocs()
	for b.Loop() {
		n := 0
		for i := 0; i < len(s); i++ {
			r := rune(s[i])
			if Start(r) {
				n++
			}
			if Part(r) {
				n++
			}
		}
		if n == 0 {
			b.Fatal(n)
		}
	}
}

func TestIdentASCIIAndBoundsWave101(t *testing.T) {
	for r := rune(0); r < 0x80; r++ {
		wantStart := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '$' || r == '_'
		wantPart := wantStart || (r >= '0' && r <= '9')
		if Start(r) != wantStart {
			t.Fatalf("Start(%#x) = %v, want %v", r, Start(r), wantStart)
		}
		if Part(r) != wantPart {
			t.Fatalf("Part(%#x) = %v, want %v", r, Part(r), wantPart)
		}
	}
	if Start(-1) || Part(-1) {
		t.Fatal("negative rune matched")
	}
}
