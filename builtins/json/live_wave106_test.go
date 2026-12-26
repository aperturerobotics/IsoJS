package json

import (
	"testing"

	jsvm "github.com/aperturerobotics/isojs/vm"
)

func BenchmarkJSONAllowListSmall(b *testing.B) {
	m := jsvm.NewDefault()
	arr := m.NewArray([]jsvm.Value{
		m.StrVal("id"),
		m.StrVal("name"),
		m.StrVal("email"),
		m.StrVal("role"),
		m.StrVal("name"),
		m.StrVal("createdAt"),
	})
	id := arr.Obj()
	b.ReportAllocs()
	for b.Loop() {
		out, err := allowList(m, id)
		if err != nil || len(out) != 5 {
			b.Fatal(err)
		}
	}
}

func TestJSONAllowListWave106(t *testing.T) {
	m := jsvm.NewDefault()
	arr := m.NewArray([]jsvm.Value{
		m.StrVal("a"),
		jsvm.NumVal(1),
		m.StrVal("a"),
		jsvm.BoolVal(true),
		m.StrVal("b"),
	})
	got, err := allowList(m, arr.Obj())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || m.Atoms.Text(got[0]) != "a" || m.Atoms.Text(got[1]) != "1" || m.Atoms.Text(got[2]) != "b" {
		t.Fatalf("unexpected allowList: %v", got)
	}
}
