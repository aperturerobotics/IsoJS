package compiler

import "testing"

func TestMethodTextStartWave82(t *testing.T) {
	cases := []struct {
		src   string
		start uint32
		keyAt uint32
		want  uint32
	}{
		{"  public   static\t\noverride  async foo() {}", 0, 35, 29},
		{"\u00a0static\u2003foo() {}", 0, 11, 11},
		{"  readonly\r\n  x = 1", 0, 14, 14},
	}
	for _, tc := range cases {
		if got := methodTextStart(tc.src, tc.start, tc.keyAt); got != tc.want {
			t.Fatalf("methodTextStart(%q) = %d, want %d", tc.src, got, tc.want)
		}
	}
}

func BenchmarkMethodTextStart(b *testing.B) {
	src := "    public   static\t\n  override   readonly   async   handleRequest(req: Request) { return req }"
	keyAt := uint32(53)
	b.ReportAllocs()
	for b.Loop() {
		if got := methodTextStart(src, 0, keyAt); got != 45 {
			b.Fatalf("unexpected %d", got)
		}
	}
}
