package iterator

import (
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

func BenchmarkIteratorErrors(b *testing.B) {
	v := vm.New(vm.RunHost{}, vm.Limits{}, vm.NewStrings())
	Setup(v)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = helperOf(v, vm.NumValue(1), "next")
		_, _, _, _ = getFlattenable(v, vm.NumValue(2), false, "Iterator.from", "Iterator.from")
	}
}
