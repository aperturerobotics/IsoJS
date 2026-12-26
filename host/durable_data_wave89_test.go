package host

import "testing"

func BenchmarkDurableDataSetGetTake(b *testing.B) {
	var d DurableData
	val := &HostValue{}
	b.ReportAllocs()
	for b.Loop() {
		d.Set(val)
		_ = d.Get()
		_ = d.Take()
	}
}
