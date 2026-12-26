package web

import "testing"

func BenchmarkParseURLCommon(b *testing.B) {
	raw := "https://api.example.com:8443/v1/users/profile/settings?tab=security&lang=en#twofa"
	b.ReportAllocs()
	for b.Loop() {
		u, err := ParseURL(raw, "")
		if err != nil || u.scheme != "https" {
			b.Fatal(err)
		}
	}
}

func BenchmarkParsedURLHref(b *testing.B) {
	u, err := ParseURL("https://api.example.com:8443/v1/users/profile/settings?tab=security&lang=en#twofa", "")
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		s := u.Href()
		if len(s) == 0 {
			b.Fatal("empty")
		}
	}
}

func BenchmarkIsDoubleDotSegment(b *testing.B) {
	segs := []string{"api", "v1", "users", "profile", "settings", "..", "%2e."}
	b.ReportAllocs()
	for b.Loop() {
		n := 0
		for _, seg := range segs {
			if isDoubleDotSegment(seg) {
				n++
			}
		}
		if n != 2 {
			b.Fatal(n)
		}
	}
}

func TestURLHelpersWave100(t *testing.T) {
	u, err := ParseURL("https://user:pass@example.com:8443/a/b/../c?x=1#top", "")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := u.Href(), "https://user:pass@example.com:8443/a/c?x=1#top"; got != want {
		t.Fatalf("Href = %q, want %q", got, want)
	}
	if got := removeTabNewline("ht\ttp://ex\nam\rple.com"); got != "http://example.com" {
		t.Fatalf("removeTabNewline = %q", got)
	}
	if !isDoubleDotSegment("..") || !isDoubleDotSegment("%2E.") || !isDoubleDotSegment(".%2e") || !isDoubleDotSegment("%2e%2E") || isDoubleDotSegment("...") {
		t.Fatal("isDoubleDotSegment mismatch")
	}
}
