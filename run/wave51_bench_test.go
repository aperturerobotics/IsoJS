package run

import "testing"

func BenchmarkRunArrayIndexLookup(b *testing.B) {
	vm := NewVM(nil, Limits{}, nil)
	keys := []Atom{
		vm.Atoms.Intern("map"),
		vm.Atoms.Intern("push"),
		vm.Atoms.Intern("forEach"),
		vm.Atoms.Intern("0"),
		vm.Atoms.Intern("42"),
		vm.Atoms.Intern("1024"),
		vm.Atoms.Intern("01"),
		vm.Atoms.Intern("customProp"),
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		hits := 0
		for _, k := range keys {
			if _, ok := vm.arrayIndex(k); ok {
				hits++
			}
		}
		if hits != 3 {
			b.Fatalf("hits = %d, want 3", hits)
		}
	}
}
