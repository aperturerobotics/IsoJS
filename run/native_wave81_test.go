package run

import "testing"

func BenchmarkStepOpErrors(b *testing.B) {
	vm := NewVM(nil, Limits{}, nil)
	b.ReportAllocs()
	for b.Loop() {
		_, _ = StepOp(vm, NativeEntryPause, 1, 0, Input{})
		_, _ = StepOp(vm, NativeOp(255), 0, 0, Input{})
	}
}
