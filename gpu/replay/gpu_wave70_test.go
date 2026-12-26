package replay

import "testing"

func BenchmarkReplayErrors(b *testing.B) {
	g := &Gpu{res: map[uint32]*resource{
		1: {kind: resBuffer},
	}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = g.getKind(&Arg{Kind: ArgNum, Num: 1}, resTexture, "a texture", "texture")
		_ = g.execPassCmd(nil, "unknownPassCmd", nil)
	}
}
