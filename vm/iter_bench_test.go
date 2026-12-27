package vm

import "testing"

func BenchmarkForInChainKeys(b *testing.B) {
	v := New(RunHost{}, Limits{}, NewStrings())
	proto := v.NewObject()
	v.Define(proto, v.Atoms.Intern("p1"), NumValue(1))
	v.Define(proto, v.Atoms.Intern("p2"), NumValue(2))
	v.Define(proto, v.Atoms.Intern("p3"), NumValue(3))
	child := v.NewObject()
	v.Heap.Get(child).Proto = proto
	v.Define(child, v.Atoms.Intern("c1"), NumValue(10))
	v.Define(child, v.Atoms.Intern("c2"), NumValue(20))
	v.Define(child, v.Atoms.Intern("p1"), NumValue(99))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		keys, err := v.forInChainKeys(child)
		if err != nil || len(keys) != 5 {
			b.Fatalf("forInChainKeys failed: len=%d err=%v", len(keys), err)
		}
	}
}
