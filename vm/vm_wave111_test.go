package vm

import "testing"

func BenchmarkVmLimitAndDeleteErrors(b *testing.B) {
	v := New(RunHost{}, Limits{}, NewStrings())
	key := v.Atoms.Intern("frozenProp")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		errVal := v.cannotDeleteError(key)
		if errVal.Kind != KindObj {
			b.Fatal("unexpected")
		}
		v.Fatal = nil
		v.stepExceeded(1000)
		if v.Fatal == nil {
			b.Fatal("expected fatal")
		}
	}
}

func TestVmErrorStringsWave111(t *testing.T) {
	v := New(RunHost{}, Limits{}, NewStrings())
	v.stepExceeded(42)
	if v.Fatal == nil || v.Fatal.Message != "The program ran more than 42 steps." {
		t.Fatalf("unexpected stepExceeded message: %+v", v.Fatal)
	}
	key := v.Atoms.Intern("foo")
	delErr := v.cannotDeleteError(key)
	msg, _ := v.Get(delErr.Obj(), v.Names.Message)
	if got, _ := v.ToString(msg); got != "Cannot delete property 'foo'." {
		t.Fatalf("cannotDeleteError got %q", got)
	}
}
