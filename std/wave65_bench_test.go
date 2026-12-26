package std

import "testing"

func BenchmarkFormatPartsSource(b *testing.B) {
	names := []string{
		"crypto", "digest", "encoding", "fetch", "fs", "path",
		"process", "secrets", "syntax", "time", "url", "zip",
	}
	b.ReportAllocs()
	b.ResetTimer()
	var sink string
	for i := 0; i < b.N; i++ {
		sink = formatPartsSource(names)
	}
	_ = sink
}

func TestFormatPartsSourceCases(t *testing.T) {
	if got, want := formatPartsSource(nil), "({ __std_parts: [] });"; got != want {
		t.Fatalf("formatPartsSource(nil) = %q, want %q", got, want)
	}
	if got, want := formatPartsSource([]string{"fs", "url"}), "({ __std_parts: [\"fs\",\"url\"] });"; got != want {
		t.Fatalf("formatPartsSource = %q, want %q", got, want)
	}
}
