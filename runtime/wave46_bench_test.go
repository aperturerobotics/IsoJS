package runtime

import (
	"strings"
	"testing"
)

func BenchmarkRuntimeNewHostStringASCII(b *testing.B) {
	s := strings.Repeat("abcdefgh", 16)
	b.ReportAllocs()
	for b.Loop() {
		hs := NewHostString(s)
		if len(hs.units) != len(s) {
			b.Fatalf("len=%d", len(hs.units))
		}
	}
}

func BenchmarkRuntimeDataCopySmallObject(b *testing.B) {
	d := Data{
		Kind: DataObject,
		Object: []DataEntry{
			{Key: NewHostString("a"), Value: NumberData(1)},
			{Key: NewHostString("b"), Value: BoolData(true)},
			{Key: NewHostString("c"), Value: NullData()},
			{Key: NewHostString("d"), Value: Data{Kind: DataArray, Array: []Data{NumberData(10), NumberData(20)}}},
		},
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		cp := d.Copy()
		if cp.Kind != DataObject || len(cp.Object) != 4 {
			b.Fatalf("unexpected copy")
		}
	}
}
