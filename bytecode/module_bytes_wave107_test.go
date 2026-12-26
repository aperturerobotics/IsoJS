package bytecode

import (
	"testing"

	psstrings "github.com/aperturerobotics/isojs/strings"
)

func makeWave107Module() *CompiledModule {
	ops := make([]Op, 256)
	pos := make([]uint32, 256)
	for i := range ops {
		ops[i] = Op{Kind: OpInt, Imm: int32(i % 64)}
		pos[i] = uint32(i % 40)
	}
	ops[len(ops)-1] = Op{Kind: OpReturn}
	return &CompiledModule{
		Source: ModuleSource{
			Name: "bench.js",
			Code: "let sum = 0; for (let i = 0; i < 100; i++) { sum += i; }",
		},
		Atoms: psstrings.ModuleStringsFromDelta("", nil, nil),
		Program: Program{
			Protos: []*FuncProto{
				{
					IsModuleEntry: true,
					Code:          ops,
					Meta: &ProtoMeta{
						Pos: pos,
					},
				},
			},
		},
	}
}

func BenchmarkBytecodeEncodeDecodeModule(b *testing.B) {
	mod := makeWave107Module()
	if _, err := EncodeModule(mod); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		raw, err := EncodeModule(mod)
		if err != nil {
			b.Fatal(err)
		}
		if _, derr := DecodeModule(raw); derr != nil {
			b.Fatal(derr)
		}
	}
}

func BenchmarkBytecodePayloadChecksum4K(b *testing.B) {
	payload := make([]byte, 4096)
	for i := range payload {
		payload[i] = byte(i * 7)
	}
	b.ReportAllocs()
	for b.Loop() {
		if h := payloadChecksum(payload); h == 0 {
			b.Fatal("zero")
		}
	}
}

func BenchmarkBytecodeDecodeEOFError(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if err := errEOF(); err == nil {
			b.Fatal("nil")
		}
	}
}

func TestBytecodeEncodeDecodeWave107(t *testing.T) {
	mod := makeWave107Module()
	raw, err := EncodeModule(mod)
	if err != nil {
		t.Fatal(err)
	}
	got, derr := DecodeModule(raw)
	if derr != nil {
		t.Fatal(derr)
	}
	if len(got.Program.Protos) != 1 || len(got.Program.Protos[0].Code) != 256 {
		t.Fatalf("unexpected decoded module: %+v", got.Program)
	}
	if _, derr := DecodeModule(raw[:4]); derr == nil {
		t.Fatal("expected error for truncated module")
	}
}
