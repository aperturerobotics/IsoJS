package engine

import (
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

func BenchmarkSortedGlobalKeys64(b *testing.B) {
	m := make(map[vm.Atom]vm.Value, 64)
	for i := range 64 {
		m[vm.Atom(i+10)] = vm.NumValue(float64(i))
	}
	b.ReportAllocs()
	for b.Loop() {
		keys := sortedGlobalKeys(m)
		if len(keys) != 64 {
			b.Fatal("bad len")
		}
	}
}
