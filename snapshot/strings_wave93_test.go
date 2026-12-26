package snapshot

import (
	"strconv"
	"testing"
)

func BenchmarkSnapshotStringsClone128(b *testing.B) {
	s := NewStrings()
	for i := range 128 {
		s.Intern("atom_" + strconv.Itoa(i))
	}
	b.ReportAllocs()
	for b.Loop() {
		cp := s.Clone()
		if len(cp.Atoms) != 128 {
			b.Fatal("bad clone")
		}
	}
}
