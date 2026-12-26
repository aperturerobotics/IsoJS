package run

import (
	"bytes"
	"strings"
	"testing"
)

func makeBenchCompiledModule() *CompiledModule {
	entries := make([]string, 32)
	for i := range entries {
		entries[i] = "ident_" + string(rune('a'+i%26))
	}
	globals := make([]Atom, 16)
	for i := range globals {
		globals[i] = Atom(i + 4)
	}
	return &CompiledModule{
		source: &ModuleSource{
			Name:       "app/main.ts",
			Code:       strings.Repeat("const x = 1 + 2;\n", 128),
			TypeScript: true,
			LineOffset: 2,
		},
		atoms: ModuleStrings{Entries: entries},
		program: &Program{
			Entry:   0,
			Globals: globals,
			Protos: []*FuncProto{
				{Name: 4, NParams: 2, Length: 2, NLocals: 4, Code: make([]Op, 32)},
			},
		},
	}
}

func BenchmarkCompiledModuleToBytes(b *testing.B) {
	m := makeBenchCompiledModule()
	b.ReportAllocs()
	b.ResetTimer()
	var sink []byte
	for i := 0; i < b.N; i++ {
		sink = m.ToBytes()
	}
	_ = sink
}

func BenchmarkCompiledModuleString(b *testing.B) {
	m := makeBenchCompiledModule()
	b.ReportAllocs()
	b.ResetTimer()
	var sink string
	for i := 0; i < b.N; i++ {
		sink = m.String()
	}
	_ = sink
}

func TestCompiledModuleToBytesRoundTripWave70(t *testing.T) {
	m := makeBenchCompiledModule()
	raw := m.ToBytes()
	if !bytes.HasPrefix(raw, []byte(psbcMagic)) {
		t.Fatalf("missing psbc magic")
	}
	decoded, err := CompiledModuleFromBytes(raw)
	if err != nil {
		t.Fatalf("CompiledModuleFromBytes failed: %v", err)
	}
	if decoded.Name() != m.Name() || decoded.Code() != m.Code() || decoded.IsTypeScript() != m.IsTypeScript() || decoded.LineOffset() != m.LineOffset() {
		t.Fatalf("round trip metadata mismatch")
	}
	if got := m.String(); got != "CompiledModule{name: \"app/main.ts\", bytes: 2176}" {
		t.Fatalf("String() = %q", got)
	}
}
