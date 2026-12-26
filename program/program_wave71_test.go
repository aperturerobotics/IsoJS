package program

import "testing"

func BenchmarkProgramSuspendRefusalErrors(b *testing.B) {
	vm := &VM{}
	vm.Host.SuspendBlockersFn = func(*VM) SuspendBlockers {
		return SuspendBlockers{
			Responses: []string{"https://example.com/a", "https://example.com/b"},
		}
	}
	ref := Refusal{Kind: RefusalOther, Message: "open handle"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = checkSuspendBlockers(vm)
		_ = refused(vm, ref)
	}
}
