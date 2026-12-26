package core

import "testing"

func BenchmarkThrownErrorString(b *testing.B) {
	e1 := &ThrownError{Value: HostValue{Kind: KindError, ErrKind: "TypeError", ErrMsg: "cannot read property"}}
	e2 := &ThrownError{Value: HostValue{Kind: KindNumber, Number: 42}}
	b.ReportAllocs()
	b.ResetTimer()
	var sink string
	for i := 0; i < b.N; i++ {
		sink = e1.Error()
		sink = e2.Error()
	}
	_ = sink
}
