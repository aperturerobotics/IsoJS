package web

import "testing"

func BenchmarkParseDomainASCII(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		h, ok := parseDomain("api.sub.example.com")
		if !ok || h != "api.sub.example.com" {
			b.Fatal(h)
		}
	}
}

func BenchmarkParseIPv4(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		h, ok := parseIPv4("192.168.1.42")
		if !ok || h != "192.168.1.42" {
			b.Fatal(h)
		}
	}
}

func TestParseDomainAndIPv4Wave100(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"example.com", "example.com", true},
		{"api.sub-1.example.com.", "api.sub-1.example.com.", true},
		{"Example.COM", "example.com", true},
		{"xn--bcher-kva.example", "xn--bcher-kva.example", true},
		{"192.168.1.42", "192.168.1.42", true},
		{"192.168.1.42.", "192.168.1.42", true},
		{"0x7f.0.0.1", "127.0.0.1", true},
		{"127.1", "127.0.0.1", true},
		{"256.0.0.1", "", false},
		{"", "", false},
	}
	for _, tc := range cases {
		got, ok := parseDomain(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("parseDomain(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}
