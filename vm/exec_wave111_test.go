package vm

import "testing"

func BenchmarkExecPrimitiveWriteError(b *testing.B) {
	v := New(RunHost{}, Limits{}, NewStrings())
	key := v.Atoms.Intern("propName")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		errVal := v.primitiveWriteError(NumVal(42), key)
		if errVal.Kind != KindObj {
			b.Fatal("unexpected")
		}
	}
}

func TestExecErrorStringsWave111(t *testing.T) {
	v := New(RunHost{}, Limits{}, NewStrings())
	key := v.Atoms.Intern("foo")
	primErr := v.primitiveWriteError(NumVal(42), key)
	pmsg, _ := v.Get(primErr.Obj(), v.Names.Message)
	if got, _ := v.ToString(pmsg); got != "Cannot create property 'foo' on number '42'." {
		t.Fatalf("primitiveWriteError got %q", got)
	}
}
