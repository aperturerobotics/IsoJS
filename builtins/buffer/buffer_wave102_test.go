package buffer

import (
	"strings"
	"testing"
)

func BenchmarkEncodingOf(b *testing.B) {
	names := []string{"utf8", "utf-8", "hex", "base64", "BASE64URL", "latin1", "utf16le"}
	b.ReportAllocs()
	for b.Loop() {
		for _, n := range names {
			if _, ok := encodingOf(n); !ok {
				b.Fatal(n)
			}
		}
	}
}

func BenchmarkBufferEncodeHex128(b *testing.B) {
	s := strings.Repeat("deadbeef01234567", 8)
	b.ReportAllocs()
	for b.Loop() {
		out := encode(s, encHex)
		if len(out) != 64 {
			b.Fatal(len(out))
		}
	}
}

func BenchmarkBufferEncodeLatin1ASCII128(b *testing.B) {
	s := strings.Repeat("abcdefgh01234567", 8)
	b.ReportAllocs()
	for b.Loop() {
		out := encode(s, encLatin1)
		if len(out) != 128 {
			b.Fatal(len(out))
		}
	}
}

func BenchmarkBufferDecodeLatin1ASCII128(b *testing.B) {
	data := []byte(strings.Repeat("abcdefgh01234567", 8))
	b.ReportAllocs()
	for b.Loop() {
		s := decode(data, encLatin1)
		if len(s) != 128 {
			b.Fatal(len(s))
		}
	}
}

func TestBufferEncodingsWave102(t *testing.T) {
	if enc, ok := encodingOf("UTF-16LE"); !ok || enc != encUTF16LE {
		t.Fatalf("UTF-16LE = (%v, %v)", enc, ok)
	}
	if _, ok := encodingOf("too-long-encoding-name"); ok {
		t.Fatal("unexpected match")
	}
	if got := encode("48656c6c6f", encHex); string(got) != "Hello" {
		t.Fatalf("hex = %q", got)
	}
	if got := decode([]byte{0x41, 0xe9, 0xff}, encLatin1); got != "A\u00e9\u00ff" {
		t.Fatalf("latin1 non-ascii = %q", got)
	}
	if got := decode([]byte("plain"), encLatin1); got != "plain" {
		t.Fatalf("latin1 ascii = %q", got)
	}
	if got := encode("plain", encLatin1); string(got) != "plain" {
		t.Fatalf("encode latin1 ascii = %q", got)
	}
}
