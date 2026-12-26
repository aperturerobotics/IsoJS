package vm

import "testing"

func BenchmarkVMClassErrors(b *testing.B) {
	v := New(RunHost{}, Limits{}, NewStrings())
	nameAtom := v.Atoms.Intern("Widget")
	fn := v.NewNativeFunc("Widget", func(_ *Vm, _ Value, _ []Value) Res { return Ok(UndefValue()) })
	b.ReportAllocs()
	b.ResetTimer()
	var sink Value
	for i := 0; i < b.N; i++ {
		sink = v.tdzError(nameAtom)
		sink = v.classCallError(fn.Obj())
	}
	_ = sink
}
