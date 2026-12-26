package foundation

import "testing"

func BenchmarkLimitsValidateErrors(b *testing.B) {
	z64 := uint64(0)
	badDepth := MaxValueDepthLimit + 1
	badSrc := 0
	cases := []Limits{
		{TimeoutMs: &z64},
		{MaxHeapBytes: &z64},
		{MaxValueDepth: &badDepth},
		{MaxSourceBytes: &badSrc},
		{MaxSteps: &z64},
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
