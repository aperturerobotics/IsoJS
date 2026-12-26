package uri

import "testing"

func BenchmarkEncodeURIComponentShort(b *testing.B) {
	in := "hello world/foo?bar=1&baz=2"
	b.ReportAllocs()
	for b.Loop() {
		out, ok := EncodeURIComponent(in)
		if !ok || len(out) == 0 {
			b.Fatal("bad encode")
		}
	}
}

func BenchmarkDecodeURIComponentShort(b *testing.B) {
	in := "hello%20world%2Ffoo%3Fbar%3D1%26baz%3D2"
	b.ReportAllocs()
	for b.Loop() {
		out, ok := DecodeURIComponent(in)
		if !ok || len(out) == 0 {
			b.Fatal("bad decode")
		}
	}
}

func BenchmarkEncodeURIComponentLong(b *testing.B) {
	in := "https://example.com/api/v1/search?q=hello world&filter=status:open&sort=created_at desc&page=10&limit=50&tag=go/lang&extra=a+b+c+d+e+f+g+h+i+j+k+l+m+n+o+p"
	b.ReportAllocs()
	for b.Loop() {
		out, ok := EncodeURIComponent(in)
		if !ok || len(out) == 0 {
			b.Fatal("bad encode")
		}
	}
}

func BenchmarkDecodeURIComponentLong(b *testing.B) {
	in, _ := EncodeURIComponent("https://example.com/api/v1/search?q=hello world&filter=status:open&sort=created_at desc&page=10&limit=50&tag=go/lang&extra=a+b+c+d+e+f+g+h+i+j+k+l+m+n+o+p")
	b.ReportAllocs()
	for b.Loop() {
		out, ok := DecodeURIComponent(in)
		if !ok || len(out) == 0 {
			b.Fatal("bad decode")
		}
	}
}

func TestURIRoundTripAndInvalidHexWave98(t *testing.T) {
	samples := []string{
		"hello world/foo?bar=1&baz=2",
		"caf\u00e9 \U0001f680",
		"https://example.com/a/b?x=1&y=2#frag",
	}
	for _, s := range samples {
		enc, ok := EncodeURIComponent(s)
		if !ok {
			t.Fatalf("encode failed for %q", s)
		}
		dec, ok := DecodeURIComponent(enc)
		if !ok || dec != s {
			t.Fatalf("roundtrip %q -> %q -> %q (ok=%v)", s, enc, dec, ok)
		}
	}
	if _, ok := DecodeURIComponent("%ZZ"); ok {
		t.Fatal("expected invalid hex to fail")
	}
	if _, ok := DecodeURIComponent("%2"); ok {
		t.Fatal("expected truncated hex to fail")
	}
}
