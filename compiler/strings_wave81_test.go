package compiler

import (
	"strconv"
	"testing"
)

func BenchmarkStringsIntern32(b *testing.B) {
	names := make([]string, 32)
	for i := range names {
		names[i] = "ident_" + strconv.Itoa(i)
	}
	b.ReportAllocs()
	for b.Loop() {
		var s Strings
		for _, name := range names {
			_ = s.Intern(name)
		}
		for _, name := range names {
			_ = s.Intern(name)
		}
	}
}
