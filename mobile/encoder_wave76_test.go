package mobile

import (
	"testing"

	"github.com/aperturerobotics/isojs/core"
)

type stubEncodeValues struct{ EncodeValues }

func (stubEncodeValues) EmitName() string { return "__emit" }

func BenchmarkMobileEncoderFormatting(b *testing.B) {
	r := FunctionReject(2)
	enc := NewValueEncoder(stubEncodeValues{})
	b.ReportAllocs()
	b.ResetTimer()
	var sink string
	for i := 0; i < b.N; i++ {
		sink = r.Reason()
		sink = enc.String()
	}
	_ = sink
	_ = core.Undefined()
}
