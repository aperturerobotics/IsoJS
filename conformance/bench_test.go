package conformance

import (
	"os"
	"testing"
)

// BenchmarkBench runs each bench program in process on a fresh VM, the
// region TimeIsoJS times, so a CPU or allocation profile covers exactly the
// work the timing table compares with psychoscript and goja.
func BenchmarkBench(b *testing.B) {
	cases, err := LoadCases("bench")
	if err != nil {
		b.Fatal(err)
	}
	for _, c := range cases {
		src, err := os.ReadFile(c.Path)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(c.Name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				RunIsoJS(string(src))
			}
		})
	}
}
