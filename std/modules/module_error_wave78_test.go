package modules

import "testing"

func BenchmarkModuleErrorString(b *testing.B) {
	ref := "app/main.ts"
	e1 := &ModuleError{Kind: ModuleErrorLoad, Specifier: "./util.ts", Referrer: &ref, Message: "not found"}
	e2 := &ModuleError{Kind: ModuleErrorParse, Name: "app/main.ts", Message: "unexpected token"}
	b.ReportAllocs()
	b.ResetTimer()
	var sink string
	for i := 0; i < b.N; i++ {
		sink = e1.Error()
		sink = e2.Error()
	}
	_ = sink
}
