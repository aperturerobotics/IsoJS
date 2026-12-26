package runtime

import "testing"

func BenchmarkRuntimeLimitsValidateErrors(b *testing.B) {
	z64 := uint64(0)
	badDepth := uint32(MaxValueDepthLimit + 1)
	cases := []Limits{
		{TimeoutMS: &z64},
		{MaxHeapBytes: &z64},
		{MaxSourceBytes: &z64},
		{MaxSteps: &z64},
		{MaxValueDepth: &badDepth},
	}
	b.ReportAllocs()
	for b.Loop() {
		for _, c := range cases {
			if err := c.Validate(); err == nil {
				b.Fatal("expected error")
			}
		}
	}
}
