package run

import "testing"

func BenchmarkRunAccessorError(b *testing.B) {
	vm := NewVM(nil, Limits{}, nil)
	key := vm.Atoms.Intern("size")
	b.ReportAllocs()
	b.ResetTimer()
	var sink Value
	for i := 0; i < b.N; i++ {
		sink = vm.AccessorError(0, key)
	}
	_ = sink
}
