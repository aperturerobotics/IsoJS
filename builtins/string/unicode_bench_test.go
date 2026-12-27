package strbuiltin

import "testing"

func BenchmarkFromUnitsASCII(b *testing.B) {
	us := make([]uint16, 256)
	for i := range us {
		us[i] = uint16('a' + (i % 26))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		s := fromUnits(us)
		if len(s) != 256 {
			b.Fatal("unexpected len")
		}
	}
}

func BenchmarkTrimJSASCII(b *testing.B) {
	s := "   \t\n\r  hello isojs javascript string trim benchmark  \r\n\t   "
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		out := trimJS(s, true, true)
		if len(out) == 0 {
			b.Fatal("empty")
		}
	}
}

func TestTrimAndFromUnits(t *testing.T) {
	if got := trimJS(" \t\u00a0hello\u2028\r\n ", true, true); got != "hello" {
		t.Fatalf("trimJS = %q, want %q", got, "hello")
	}
	if got := fromUnits([]uint16{'a', 0xD83D, 0xDE00, 'b'}); got != "a😀b" {
		t.Fatalf("fromUnits surrogate pair = %q", got)
	}
}
