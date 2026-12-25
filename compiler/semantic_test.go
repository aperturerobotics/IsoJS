package compiler

import (
	"fmt"
	"strings"
	"testing"
)

// earlyCallProgram returns a program of n hoisted functions, each called before
// its declaration, and n constants.
func earlyCallProgram(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "f%d();\nconst c%d = %d;\nfunction f%d() { const l = %d; return l + c%d; }\n", i, i, i, i, i, i)
	}
	return b.String()
}

// BenchmarkAnalyzeEarlyCalls measures compiling a program whose constants and
// early calls grow together, as in a bundled module. The time per function
// stays level as the program grows.
func BenchmarkAnalyzeEarlyCalls(b *testing.B) {
	for _, n := range []int{1000, 4000, 16000} {
		src := earlyCallProgram(n)
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			for b.Loop() {
				if _, err := CompileESModule(src, false, NewStrings()); err != nil {
					b.Fatal(err.Message)
				}
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*n), "ns/func")
		})
	}
}
