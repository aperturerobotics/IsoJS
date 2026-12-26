package strings

import (
	stdstrings "strings"
	"testing"
)

func BenchmarkLossyUTF8Invalid(b *testing.B) {
	in := []byte(stdstrings.Repeat("hello world ascii prefix ", 8) + "\xff\xfe" + stdstrings.Repeat("trailing text ", 8))
	b.ReportAllocs()
	for b.Loop() {
		s := LossyUTF8(in)
		if len(s) == 0 {
			b.Fatal("empty")
		}
	}
}

func TestLossyUTF8InvalidSubpartsWave99(t *testing.T) {
	got := LossyUTF8([]byte("abc\xff\xfe\xe2\x82def"))
	want := "abc\uFFFD\uFFFD\uFFFDdef"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
