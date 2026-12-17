package strbuiltin

import (
	"math/rand/v2"
	"strings"
	"testing"
)

// TestRegExpSourceMatchesRuneScan checks regexpSource's byte scan against
// the rune by rune scan it replaced, on fixed patterns and on random ones
// built from every piece the scan treats specially, and that a pattern it
// leaves unchanged comes back as the same string.
func TestRegExpSourceMatchesRuneScan(t *testing.T) {
	// Fixed cases, then random concatenations of the special pieces.
	pieces := []string{"a", "/", "\\", "[", "]", "\n", "\r", "\u2028", "\u2029", "é", "😀", "\xed\xa0\x80", "\xe2\x80", "\xe2"}
	pats := []string{"", "a", "a/b", "[/]", "\\/", "\\\n", "\n", "a\u2028b", "\\\u2029", "[\\]/]/", "\\"}
	rng := rand.New(rand.NewPCG(1, 2))
	for range 5000 {
		var b strings.Builder
		for range rng.IntN(8) {
			b.WriteString(pieces[rng.IntN(len(pieces))])
		}
		pats = append(pats, b.String())
	}
	for _, p := range pats {
		got, want := regexpSource(p), runeRegExpSource(p)
		if got != want {
			t.Fatalf("regexpSource(%q) = %q, want %q", p, got, want)
		}
	}
	if p := "a\\d+[x/]"; regexpSource(p) != p {
		t.Fatalf("regexpSource(%q) edited a pattern with nothing to escape", p)
	}
}

// runeRegExpSource is the rune by rune regexpSource it replaced, kept as
// the oracle for its byte scan.
func runeRegExpSource(pattern string) string {
	// An empty pattern has the source (?:); otherwise escape slashes outside
	// character classes and line terminators, tracking whether the scan is inside
	// a class.
	if pattern == "" {
		return emptyRegExpSource
	}
	var out strings.Builder
	inClass := false
	for i := 0; i < len(pattern); {
		c, size := decodeWTF8(pattern[i:])
		i += size
		switch c {
		case '\\':
			out.WriteByte('\\')
			if i < len(pattern) {
				next, n := decodeWTF8(pattern[i:])
				i += n
				out.WriteString(runeEscapeLineTerminator(next, true))
			}
			continue
		case '/':
			if !inClass {
				out.WriteString("\\/")
				continue
			}
		case '[':
			inClass = true
		case ']':
			inClass = false
		}
		out.WriteString(runeEscapeLineTerminator(c, false))
	}
	return out.String()
}

// runeEscapeLineTerminator spells a line terminator as an escape; escaped
// tells whether a backslash already precedes it.
func runeEscapeLineTerminator(c rune, escaped bool) string {
	prefix := "\\"
	if escaped {
		prefix = ""
	}
	switch c {
	case '\n':
		return prefix + "n"
	case '\r':
		return prefix + "r"
	case 0x2028:
		return prefix + "u2028"
	case 0x2029:
		return prefix + "u2029"
	}
	return string(appendWTF8(nil, c))
}
