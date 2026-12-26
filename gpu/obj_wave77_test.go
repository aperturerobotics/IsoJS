package gpu

import "testing"

func BenchmarkGPUObjErrors(b *testing.B) {
	o := Obj{fields: map[string]Arg{
		"flag": {Kind: ArgNum, N: 1},
		"name": {Kind: ArgNum, N: 2},
	}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = o.Bool("flag", false)
		_, _, _ = o.Str("name")
	}
}
