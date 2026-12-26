package engine

import (
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

func BenchmarkDynamicFunctionCtor(b *testing.B) {
	sess := NewSessionWithConfig(SessionConfig{AllowDynamicFunction: true})
	v := sess.vm
	fn := v.GetGlobal("Function")
	args := []vm.Value{v.StrVal("a"), v.StrVal("b"), v.StrVal("c"), v.StrVal("return a + b + c")}
	b.ReportAllocs()
	for b.Loop() {
		r := v.Call(fn, vm.UndefValue(), args)
		if r.IsErr {
			b.Fatalf("err: %v", r)
		}
	}
}
