package vm

import "testing"

func BenchmarkCalleeNameLookup(b *testing.B) {
	v := New(RunHost{}, Limits{}, NewStrings())
	atom := v.Atoms.Intern("myHandler")
	callees := make([][2]uint32, 64)
	for i := range callees {
		callees[i] = [2]uint32{uint32(i * 4), uint32(atom)}
	}
	fn := &FuncProto{Callees: callees}
	v.Frames = []*Frame{{Func: fn, PC: 1}}
	b.ReportAllocs()
	var sink int
	for i := 0; i < b.N; i++ {
		for j := 0; j < 64; j++ {
			v.Frames[0].PC = j*4 + 1
			sink += len(v.calleeName())
		}
	}
	if sink == 0 {
		b.Fatal("unexpected")
	}
}

func TestCalleeNameWave110(t *testing.T) {
	v := New(RunHost{}, Limits{}, NewStrings())
	a0 := v.Atoms.Intern("first")
	a1 := v.Atoms.Intern("second")
	fn := &FuncProto{Callees: [][2]uint32{{4, uint32(a0)}, {12, uint32(a1)}}}
	v.Frames = []*Frame{{Func: fn, PC: 5}}
	if got := v.calleeName(); got != "first" {
		t.Fatalf("got %q, want first", got)
	}
	v.Frames[0].PC = 13
	if got := v.calleeName(); got != "second" {
		t.Fatalf("got %q, want second", got)
	}
	v.Frames[0].PC = 9
	if got := v.calleeName(); got != calleeFallback {
		t.Fatalf("got %q, want %q", got, calleeFallback)
	}
}
