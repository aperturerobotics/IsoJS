package snapshot

import "testing"

func BenchmarkSnapshotObjClone32Props(b *testing.B) {
	proto := ID(1)
	o := NewObj(&proto, ObjKind(0))
	for i := range 32 {
		o.SetProp(Atom(i+10), PropSlot{})
	}
	b.ReportAllocs()
	for b.Loop() {
		cp := o.Clone()
		if len(cp.Props) != 32 {
			b.Fatal("bad clone")
		}
	}
}
