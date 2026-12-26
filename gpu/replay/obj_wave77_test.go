package replay

import "testing"

func BenchmarkReplayObjErrors(b *testing.B) {
	o := Obj{fields: map[string]Arg{
		"items": {Kind: ArgNum, Num: 1},
		"name":  {Kind: ArgNum, Num: 2},
		"flag":  {Kind: ArgNum, Num: 3},
	}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = o.List("items")
		_, _, _ = o.Str("name")
		_, _ = o.Bool("flag", false)
	}
}
