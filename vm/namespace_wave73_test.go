package vm

import "testing"

func BenchmarkVMNamespaceRoot(b *testing.B) {
	v := New(RunHost{}, Limits{}, NewStrings())
	cur := v.NsRef(NsPath{Name: v.Atoms.Intern("api"), Root: true})
	for _, seg := range []string{"v1", "projects", "issues", "comments"} {
		cur = v.nsMember(cur.Obj(), v.Atoms.Intern(seg))
	}
	id := cur.Obj()
	b.ReportAllocs()
	b.ResetTimer()
	var sink string
	for i := 0; i < b.N; i++ {
		sink = v.NamespaceRoot(id)
	}
	_ = sink
}

func BenchmarkVMNamespaceNotData(b *testing.B) {
	v := New(RunHost{}, Limits{}, NewStrings())
	cur := v.NsRef(NsPath{Name: v.Atoms.Intern("api"), Root: true})
	cur = v.nsMember(cur.Obj(), v.Atoms.Intern("v1"))
	id := cur.Obj()
	b.ReportAllocs()
	b.ResetTimer()
	var sink Value
	for i := 0; i < b.N; i++ {
		sink = v.NamespaceNotData("Object.entries", id)
	}
	_ = sink
}
