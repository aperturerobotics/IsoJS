package vm

import "testing"

func BenchmarkReachesContainerSmallTree(b *testing.B) {
	v := New(RunHost{}, Limits{}, NewStrings())
	container := v.NewObject()
	v.Heap.Get(container).Contained = true
	root := v.NewObject()
	child1 := v.NewObject()
	child2 := v.NewObject()
	v.Define(child1, v.Atoms.Intern("x"), NumValue(1))
	v.Define(child2, v.Atoms.Intern("y"), NumValue(2))
	v.Define(root, v.Atoms.Intern("a"), ObjValue(child1))
	v.Define(root, v.Atoms.Intern("b"), ObjValue(child2))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if v.reachesContainer(container, root) {
			b.Fatal("unexpected cycle")
		}
	}
}
