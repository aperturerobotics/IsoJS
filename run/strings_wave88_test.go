package run

import (
	"strconv"
	"testing"
)

func BenchmarkStringsClone128(b *testing.B) {
	s := &Strings{index: make(map[string]Atom, 128)}
	for i := range 128 {
		s.Intern("prop_" + strconv.Itoa(i))
	}
	b.ReportAllocs()
	for b.Loop() {
		cp := s.Clone()
		if cp.Len() != s.Len() {
			b.Fatal("len mismatch")
		}
	}
}
