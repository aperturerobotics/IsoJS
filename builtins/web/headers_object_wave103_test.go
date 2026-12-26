package web

import (
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

func BenchmarkHeaderNameAndValue(b *testing.B) {
	m := vm.NewDefault()
	names := []string{"content-type", "X-Request-Id", "cache-control", "authorization"}
	vals := []string{"  application/json; charset=utf-8  ", "abc-123-def-456", "no-cache, no-store", "Bearer tok_1234567890"}
	b.ReportAllocs()
	for b.Loop() {
		for i := range names {
			if _, err := headerName(m, names[i]); err != nil {
				b.Fatal(err)
			}
			if _, err := headerValue(m, names[i], vals[i]); err != nil {
				b.Fatal(err)
			}
		}
	}
}

func TestHeaderNameAndValueWave103(t *testing.T) {
	m := vm.NewDefault()
	if got, err := headerName(m, "Content-Type"); err != nil || got != "content-type" {
		t.Fatalf("headerName = (%q, %v)", got, err)
	}
	if got, err := headerName(m, "x-ok"); err != nil || got != "x-ok" {
		t.Fatalf("headerName lower = (%q, %v)", got, err)
	}
	if _, err := headerName(m, "bad name"); err == nil {
		t.Fatal("expected invalid header name error")
	}
	if got, err := headerValue(m, "x", " \t hello \r\n "); err != nil || got != "hello" {
		t.Fatalf("headerValue = (%q, %v)", got, err)
	}
	if _, err := headerValue(m, "x", "bad\x00val"); err == nil {
		t.Fatal("expected NUL error")
	}
	if _, err := headerValue(m, "x", "bad\u0100val"); err == nil {
		t.Fatal("expected >0xff error")
	}
}
