package collections

import (
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

func BenchmarkCollectionsErrors(b *testing.B) {
	m := vm.New(vm.RunHost{}, vm.Limits{}, vm.NewStrings())
	Setup(m)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _, _ = requireTable(m, vm.NumValue(1), false, "get")
		_, _ = requirePromise(m, vm.NumValue(2), "then")
	}
}
