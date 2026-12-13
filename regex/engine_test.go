package regex

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"
	"unicode/utf8"
)

// reGroups compiles pattern with flags and returns the groups of its first match in input from start,
// with "<u>" for groups that did not participate; ok is false when there is no match.
func reGroups(t *testing.T, pattern, flags, input string, start int) ([]string, bool) {
	t.Helper()
	re, _, err := Compile(pattern, flags)
	if err != nil {
		t.Fatalf("compile /%s/%s: %v", pattern, flags, err)
	}
	u := testUnits(input)
	m := re.FindFrom(u, start)
	if m == nil {
		return nil, false
	}
	out := make([]string, len(m.Groups))
	for i, g := range m.Groups {
		if !g.Valid {
			out[i] = "<u>"
			continue
		}
		out[i] = wtf(u[g.Start:g.End]...)
	}
	return out, true
}

func TestRegexEngineMatches(t *testing.T) {
	cases := []struct {
		pattern, flags, input string
		want                  []string // nil means no match
	}{
		// Builtin classes.
		{"\\d+", "", "ab123c", []string{"123"}},
		{"\\D+", "", "12ab3", []string{"ab"}},
		{"\\w+", "", "-- a_Z9 --", []string{"a_Z9"}},
		{"\\W+", "", "ab-+cd", []string{"-+"}},
		{"\\s+", "", "a \t\u00a0\ufeffb", []string{" \t\u00a0\ufeff"}},
		{"\\S+", "", "  xy  ", []string{"xy"}},
		{"\\s", "", "abc", nil},
		// Word boundaries.
		{"\\bfoo\\b", "", "a foo b", []string{"foo"}},
		{"\\bfoo\\b", "", "afoob", nil},
		{"\\Boo\\B", "", "afoob", []string{"oo"}},
		{"\\Bfoo", "", "foo", nil},
		{"o\\b", "", "foo", []string{"o"}},
		// Character escapes.
		{"\\n\\r\\t\\f\\v", "", "x\n\r\t\f\vy", []string{"\n\r\t\f\v"}},
		{"\\0", "", "a\x00b", []string{"\x00"}},
		{"\\x41\\x6a", "", "zAjz", []string{"Aj"}},
		{"\\xZ", "", "xZ", []string{"xZ"}},
		{"\\x4", "", "x4", []string{"x4"}},
		{"\\u0041\\u00e9", "", "Aé", []string{"Aé"}},
		{"\\u00G1", "", "u00G1", []string{"u00G1"}},
		{"\\u{1F600}", "u", "a😀", []string{"😀"}},
		{"\\u{41}", "", "A", []string{"A"}},
		{"\\cJ", "", "a\nb", []string{"\n"}},
		{"\\cj", "", "a\nb", []string{"\n"}},
		{"\\c1", "", "c1", nil},
		{"\\c1", "", "\\c1", []string{"\\c1"}},
		{"\\c", "", "c", nil},
		{"\\c", "", "\\c", []string{"\\c"}},
		{"\\k", "", "k", []string{"k"}},
		{"\\.", "", "a.b", []string{"."}},
		// Backreferences.
		{"(a)(b)\\2\\1", "", "xabba", []string{"abba", "a", "b"}},
		{"(\\w)\\1", "", "abccd", []string{"cc", "c"}},
		{"(a)\\1", "i", "aA", []string{"aA", "a"}},
		{"(?<q>['\"]).*?\\k<q>", "", "say 'hi' \"x\"", []string{"'hi'", "'"}},
		{"\\1(a)", "", "a", []string{"a", "a"}},
		{"(a)|\\1b", "", "b", []string{"b", "<u>"}},
		{"(abc)\\1", "", "abcab", nil},
		{"(a)\\1", "", "ab", nil},
		{"(a)(b)(c)(d)(e)(f)(g)(h)(i)(j)\\10", "", "abcdefghijj", []string{"abcdefghijj", "a", "b", "c", "d", "e", "f", "g", "h", "i", "j"}},
		// Groups and lookaround.
		{"(?:ab)+", "", "xababy", []string{"abab"}},
		{"a(?=b)", "", "acab", []string{"a"}},
		{"a(?!b)", "", "abac", []string{"a"}},
		{"(?<=\\$)\\d+", "", "a1 $42", []string{"42"}},
		{"(?<!\\$)\\b\\d+", "", "$1 2", []string{"2"}},
		{"(?<=a)b", "", "cb", nil},
		{"(?!a)", "", "a", []string{""}},
		{"(?=(a+))a*b\\1", "", "baaabac", []string{"aba", "a"}},
		{"(?<year>\\d{4})-(?<month>\\d{2})", "", "on 2024-05!", []string{"2024-05", "2024", "05"}},
		// Quantifiers.
		{"a{2}", "", "aaa", []string{"aa"}},
		{"a{2,}", "", "aaaab", []string{"aaaa"}},
		{"a{1,3}", "", "aaaaa", []string{"aaa"}},
		{"a{2,3}?", "", "aaaa", []string{"aa"}},
		{"a{2,}?", "", "aaaa", []string{"aa"}},
		{"a+?", "", "aaa", []string{"a"}},
		{"a*?b", "", "aaab", []string{"aaab"}},
		{"a??b", "", "ab", []string{"ab"}},
		{"(a|ab)(c|bcd)(d*)", "", "abcd", []string{"abcd", "a", "bcd", ""}},
		{"(a*)*b", "", "aab", []string{"aab", "aa"}},
		{"(a*)*b", "", "b", []string{"b", "<u>"}},
		{"(a*)+b", "", "b", []string{"b", ""}},
		{"(a*?)*?b", "", "aab", []string{"aab", "a"}},
		{"(?:a|())*?x", "", "x", []string{"x", "<u>"}},
		{"a{3}", "", "aa", nil},
		{"a{,2}", "", "a{,2}", []string{"a{,2}"}},
		{"a{x}", "", "a{x}", []string{"a{x}"}},
		{"a{1", "", "a{1", []string{"a{1"}},
		{"a{1,2", "", "a{1,2", []string{"a{1,2"}},
		{"a{1,x}", "", "a{1,x}", []string{"a{1,x}"}},
		{"{", "", "{", []string{"{"}},
		// Alternation.
		{"cat|dog|bird", "", "a bird", []string{"bird"}},
		{"(a)|(b)", "", "b", []string{"b", "<u>", "b"}},
		{"|a", "", "a", []string{""}},
		// Character classes.
		{"[a-c]+", "", "xbcay", []string{"bca"}},
		{"[^a-c]+", "", "abxyc", []string{"xy"}},
		{"[\\d.]+", "", "v1.25x", []string{"1.25"}},
		{"[\\D]+", "", "12ab3", []string{"ab"}},
		{"[\\w-]+", "", " a-b ", []string{"a-b"}},
		{"[a-\\d]+", "", "x-a1", []string{"-a1"}},
		{"[\\b]", "", "a\bb", []string{"\b"}},
		{"[\\x41-\\x43]+", "", "zABCD", []string{"ABC"}},
		{"[\\u0061\\n]+", "", "-a\na-", []string{"a\na"}},
		{"[a-]+", "", "x-a-", []string{"-a-"}},
		{"[]", "", "a", nil},
		{"[^]", "", "\n", []string{"\n"}},
		{"[a-z]", "i", "Q", []string{"Q"}},
		{"[A-Z]", "i", "q", []string{"q"}},
		{"[^a-z]", "i", "Q", nil},
		{"[x-z]", "i", "a", nil},
		// Case folding.
		{"abc", "i", "xABCx", []string{"ABC"}},
		{"ß", "i", "ẞ", nil},
		{"ß", "iu", "ẞ", []string{"ẞ"}},
		{"abc", "", "ABC", nil},
		// Dot and dotAll.
		{"a.b", "", "a\nb", nil},
		{"a.b", "", "a\u2028b", nil},
		{"a.b", "s", "a\nb", []string{"a\nb"}},
		{"a.c", "", "a😀c", nil},
		{"a.c", "u", "a😀c", []string{"a😀c"}},
		{"😀+", "", "😀😀", []string{"😀"}},
		{"😀+", "u", "😀😀", []string{"😀😀"}},
		{"[😀]", "", "😀", []string{wtf(0xD83D)}},
		{"[😀]", "u", "😀", []string{"😀"}},
		{"^.$", "u", "😀", []string{"😀"}},
		{"^.$", "", "😀", nil},
		{"\\ud83d", "u", wtf(0xD83D), []string{wtf(0xD83D)}},
		{".", "u", wtf(0xD83D), []string{wtf(0xD83D)}},
		{"\\ud83d", "", wtf(0xD83D, 0xDE00), []string{wtf(0xD83D)}},
		// Anchors with and without multiline.
		{"^b", "", "a\nb", nil},
		{"^b", "m", "a\nb", []string{"b"}},
		{"^b", "m", "a\rb", []string{"b"}},
		{"^b", "m", "a\u2028b", []string{"b"}},
		{"^b", "m", "a\u2029b", []string{"b"}},
		{"^b", "m", "ab", nil},
		{"a$", "", "a\nb", nil},
		{"a$", "m", "a\nb", []string{"a"}},
		{"a$", "m", "a\rb", []string{"a"}},
		{"a$", "m", "ab", nil},
		{"a$", "", "ba", []string{"a"}},
		{"^$", "", "", []string{""}},
		{"^$", "m", "x\n\ny", []string{""}},
	}
	for _, c := range cases {
		got, ok := reGroups(t, c.pattern, c.flags, c.input, 0)
		what := "/" + c.pattern + "/" + c.flags + " on " + strconv.Quote(c.input)
		if c.want == nil {
			if ok {
				t.Errorf("%s matched %q, want no match", what, got)
			}
			continue
		}
		if !ok {
			t.Errorf("%s: no match, want %q", what, c.want)
			continue
		}
		if strings.Join(got, "|") != strings.Join(c.want, "|") || len(got) != len(c.want) {
			t.Errorf("%s = %q, want %q", what, got, c.want)
		}
	}
}

func TestRegexEngineSyntaxErrors(t *testing.T) {
	bad := []struct{ pattern, flags string }{
		{"*a", ""},
		{"+", ""},
		{"?", ""},
		{"(", ""},
		{"(?", ""},
		{"(?:a", ""},
		{"(?=a", ""},
		{"(?!a", ""},
		{"(?<", ""},
		{"(?<=a", ""},
		{"(?<!a", ""},
		{"(?<>a)", ""},
		{"(?<name", ""},
		{"(?<n>a", ""},
		{"(?x)", ""},
		{"(?:(", ""},
		{"(?=(", ""},
		{"(?!(", ""},
		{"(?<=(", ""},
		{"(?<n>(", ""},
		{"(a|(", ""},
		{"a)", ""},
		{"a{3,1}", ""},
		{"\\", ""},
		{"\\k<", "u"},
		{"\\k<>", "u"},
		{"\\k<n>", "u"},
		{"(?<a>x)\\k<b>", ""},
		{"(\\k<b>)", "u"},
		{"[a", ""},
		{"[\\", ""},
		{"[z-a]", ""},
		{"[\\u{110000}]", "u"},
		{"\\u{110000}", "u"},
		{"\\u{12x}", "u"},
		{"\\u{12", "u"},
		{"\\u{}", "u"},
		{"a", "gg"},
		{"a", "q"},
		{"a", "uv"},
	}
	for _, c := range bad {
		if _, _, err := Compile(c.pattern, c.flags); err == nil {
			t.Errorf("/%s/%s compiled, want an error", c.pattern, c.flags)
		}
	}
	if _, flags, err := Compile("a", "yvsmigd"); err != nil || flags != "dgimsvy" {
		t.Errorf("flags = %q, %v", flags, err)
	}
}

func TestRegexEngineFindFrom(t *testing.T) {
	re, _, err := Compile("a", "y")
	if err != nil {
		t.Fatal(err)
	}
	u := testUnits("bab")
	if m := re.FindFrom(u, 0); m != nil {
		t.Errorf("sticky match at 0 = %v", m.Groups)
	}
	if m := re.FindFrom(u, 1); m == nil || m.Start() != 1 || m.End() != 2 {
		t.Errorf("sticky match at 1 = %v", m)
	}
	if re.FindFrom(u, -1) != nil || re.FindFrom(u, 4) != nil {
		t.Error("out of range start matched")
	}
	if m := re.FindFrom(u, 3); m != nil {
		t.Errorf("sticky match at end = %v", m.Groups)
	}
	if got, _ := reGroups(t, "b", "", "abab", 2); got[0] != "b" {
		t.Errorf("match from 2 = %q", got)
	}
	// Catastrophic backtracking gives up instead of running forever.
	if got, ok := reGroups(t, "(a*)*b", "", strings.Repeat("a", 40), 0); ok {
		t.Errorf("runaway match = %q", got)
	}

	// Duplicate names across alternatives resolve to whichever participated.
	re, _, err = Compile("(?<x>a)|(?<x>b)", "")
	if err != nil {
		t.Fatal(err)
	}
	m := re.FindFrom(testUnits("b"), 0)
	if m == nil || len(m.NamedOrder) != 1 {
		t.Fatalf("duplicate names = %v", m)
	}
	if g := m.NamedGroup("x"); !g.Valid || g.Start != 0 || g.End != 1 {
		t.Errorf("NamedGroup(x) = %+v", g)
	}
	if g := m.NamedGroup("y"); g.Valid {
		t.Errorf("NamedGroup(y) = %+v", g)
	}
	m.NamedMap["z"] = []int{99}
	if g := m.NamedGroup("z"); g.Valid {
		t.Errorf("NamedGroup(z) = %+v", g)
	}
}

func TestRegexEngineHelpers(t *testing.T) {
	for _, r := range []uint32{'\n', '\r', 0x2028, 0x2029} {
		if !isLineTerminator(r) {
			t.Errorf("isLineTerminator(%U) = false", r)
		}
	}
	for _, r := range []uint32{' ', 'a', 0x2027, 0x0085} {
		if isLineTerminator(r) {
			t.Errorf("isLineTerminator(%U) = true", r)
		}
	}
	for _, r := range []uint32{'a', 'z', 'A', 'Z', '0', '9', '_'} {
		if !isWordChar(r) {
			t.Errorf("isWordChar(%U) = false", r)
		}
	}
	for _, r := range []uint32{'-', ' ', 'é', '@', '[', '`', '{', '/', ':'} {
		if isWordChar(r) {
			t.Errorf("isWordChar(%U) = true", r)
		}
	}
	for _, c := range []struct {
		r  uint32
		v  uint32
		ok bool
	}{{'0', 0, true}, {'9', 9, true}, {'a', 10, true}, {'f', 15, true}, {'A', 10, true}, {'F', 15, true}, {'g', 0, false}, {'G', 0, false}, {'/', 0, false}, {':', 0, false}} {
		if v, ok := hexDigit(c.r); v != c.v || ok != c.ok {
			t.Errorf("hexDigit(%U) = %d, %v", c.r, v, ok)
		}
	}
}

// testUnits splits WTF-8 string s into UTF-16 code units.
func testUnits(s string) []uint16 {
	var out []uint16
	for i := 0; i < len(s); {
		cp, size := decodeWTF8(s[i:])
		i += size
		if cp > 0xFFFF {
			hi, lo := utf16.EncodeRune(cp)
			out = append(out, uint16(hi), uint16(lo))
			continue
		}
		out = append(out, uint16(cp))
	}
	return out
}

// wtf joins UTF-16 code units into a WTF-8 string, keeping a lone
// surrogate as its three byte form.
func wtf(us ...uint16) string {
	var b []byte
	for i := 0; i < len(us); i++ {
		u := rune(us[i])
		if utf16.IsSurrogate(u) && i+1 < len(us) {
			if cp := utf16.DecodeRune(u, rune(us[i+1])); cp != utf8.RuneError {
				b = utf8.AppendRune(b, cp)
				i++
				continue
			}
		}
		if utf16.IsSurrogate(u) {
			b = append(b, wtf8SurrogateLead, byte(0x80|(u>>6)&0x3F), byte(0x80|u&0x3F))
			continue
		}
		b = utf8.AppendRune(b, u)
	}
	return string(b)
}
