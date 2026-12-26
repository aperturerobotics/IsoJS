package core

import "testing"

func BenchmarkValidateBalancedSyntax(b *testing.B) {
	src := "function render(items) { return items.map((x) => ({ id: x[0], val: (x[1] + 1) * 2 })); }"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := validateBalancedSyntax(src); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDefaultEngineExecute(b *testing.B) {
	eng := defaultScriptEngine{}
	compiled := Compiled{Source: "return __input();"}
	cfg := ExecuteConfig{
		Globals: []NamedGlobal{
			{Name: "other", Value: Null()},
			{Name: "__input", Value: FunctionValue(func(_ []HostValue, _ *CallContext) (HostValue, error) {
				return BoolValue(true), nil
			})},
		},
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := eng.Execute(compiled, cfg)
		if out.Diagnostic != nil {
			b.Fatal(out.Diagnostic)
		}
	}
}
