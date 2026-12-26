package run

import "testing"

func BenchmarkProgramClone32(b *testing.B) {
	p := &Program{
		Protos:  make([]*FuncProto, 32),
		Globals: make([]Atom, 16),
		BigInts: []string{"123456789012345678901234567890"},
	}
	for i := range p.Protos {
		p.Protos[i] = &FuncProto{
			Code: make([]Op, 24),
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		cp := p.Clone()
		if len(cp.Protos) != 32 || len(cp.Protos[0].Code) != 24 {
			b.Fatal("bad clone")
		}
	}
}
