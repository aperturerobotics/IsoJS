package cldr

import (
	"bufio"
	"os"
	"strings"
	"testing"
)

// TestFallbackMatchesICU4X walks the fallback chain of every tag in
// testdata/fallback.txt and compares it with the chain ICU4X walked.
func TestFallbackMatchesICU4X(t *testing.T) {
	f, err := os.Open("testdata/fallback.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	n := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		tag, want, _ := strings.Cut(sc.Text(), "\t")
		l, _ := ParseLocale(tag)
		var got []string
		Fallback(l, func(c Locale) bool {
			got = append(got, c.String())
			return len(got) < 20
		})
		if g := strings.Join(got, " "); g != want {
			t.Errorf("Fallback(%q) = %s; want %s", tag, g, want)
		}
		n++
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if n < 500 {
		t.Fatalf("read %d tags; want the generated set", n)
	}
}

// TestParseLocale checks the subdivision, variant and numbering system rules.
func TestParseLocale(t *testing.T) {
	cases := []struct {
		tag, want, nu string
	}{
		{"EN-latn-us", "en-Latn-US", ""},
		{"en-u-sd-gbsct", "en-GB-u-sd-gbsct", ""},
		{"en-US-u-sd-gbsct", "en-US", ""},
		{"ca-ES-valencia-fonipa", "ca-ES-valencia", ""},
		{"ar-EG-u-ca-islamic-nu-latn", "ar-EG", "latn"},
		{"en-x-u-nu-thai", "en", ""},
		{"root", "und", ""},
	}
	for _, c := range cases {
		l, nu := ParseLocale(c.tag)
		if l.String() != c.want || nu != c.nu {
			t.Errorf("ParseLocale(%q) = %s, %q; want %s, %q", c.tag, l, nu, c.want, c.nu)
		}
	}
}
