package vm

import "testing"

func BenchmarkVMApiErrors(b *testing.B) {
	v := New(RunHost{}, Limits{}, NewStrings())
	badStr := v.StrVal("not-a-bigint")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = v.ToBigInt(badStr)
		_, _ = v.MethodOf(NullValue(), "toString")
		_, _ = v.CallMethod(NumValue(1), "missing")
	}
}
