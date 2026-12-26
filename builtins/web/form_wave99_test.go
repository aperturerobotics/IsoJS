package web

import "testing"

func BenchmarkParseQueryPlain(b *testing.B) {
	q := "?foo=bar&alpha=123&beta=hello&gamma=world&delta=true&epsilon=42&zeta=ok&eta=done"
	b.ReportAllocs()
	for b.Loop() {
		out := parseQuery(q)
		if len(out) != 8 {
			b.Fatal(len(out))
		}
	}
}

func BenchmarkParseQueryEncoded(b *testing.B) {
	q := "q=hello+world%21&redirect=https%3A%2F%2Fexample.com%2Fa%3Fb%3D1&tag=go+lang&name=foo%20bar"
	b.ReportAllocs()
	for b.Loop() {
		out := parseQuery(q)
		if len(out) != 4 {
			b.Fatal(len(out))
		}
	}
}

func BenchmarkFormSerialize(b *testing.B) {
	pairs := []Pair{
		{Name: "q", Value: "hello world!"},
		{Name: "redirect", Value: "https://example.com/a?b=1"},
		{Name: "tag", Value: "go lang"},
		{Name: "page", Value: "12"},
		{Name: "sort", Value: "created_at"},
		{Name: "order", Value: "desc"},
	}
	b.ReportAllocs()
	for b.Loop() {
		s := Serialize(pairs)
		if len(s) == 0 {
			b.Fatal("empty")
		}
	}
}

func TestFormParseAndSerializeWave99(t *testing.T) {
	pairs := parseQuery("?a=1&b=hello+world%21&&c=caf%C3%A9&bad=\xff")
	if len(pairs) != 4 {
		t.Fatalf("got %d pairs: %+v", len(pairs), pairs)
	}
	if pairs[0] != (Pair{Name: "a", Value: "1"}) ||
		pairs[1] != (Pair{Name: "b", Value: "hello world!"}) ||
		pairs[2] != (Pair{Name: "c", Value: "caf\u00e9"}) ||
		pairs[3] != (Pair{Name: "bad", Value: "\uFFFD"}) {
		t.Fatalf("unexpected pairs: %+v", pairs)
	}
	got := Serialize([]Pair{{Name: "q", Value: "a b!"}, {Name: "x", Value: "1"}})
	if want := "q=a+b%21&x=1"; got != want {
		t.Fatalf("Serialize: got %q, want %q", got, want)
	}
}
