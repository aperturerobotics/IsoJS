package sessions

import "testing"

func BenchmarkNewObjIdsUnused(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		o := NewObjIds()
		o.Forget(1)
		_ = o.TableBytes()
	}
}
