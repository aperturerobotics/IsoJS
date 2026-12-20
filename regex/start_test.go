package regex

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// TestStartSetSkipsOnlyNonStarts checks that searching with the start set
// and the input start anchor
// finds the same match, groups included, as trying every position, over
// patterns that exercise each node kind and inputs mixing ASCII, other BMP
// text, surrogate pairs and lone surrogates.
func TestStartSetSkipsOnlyNonStarts(t *testing.T) {
	patterns := []struct{ pattern, flags string }{
		{`id=(\d+)`, "g"}, {`b`, ""}, {`ab|cd`, ""}, {`(?:x|)y`, ""}, {`a*b`, ""},
		{`a+b`, ""}, {`a{0,2}c`, ""}, {`a{2}`, ""}, {`[a-c]x`, ""}, {`[^a]b`, ""},
		{`[é-ü]`, ""}, {`é`, ""}, {`É`, "i"}, {`K`, "i"}, {`k`, "iu"}, {`s`, "iu"},
		{`\u{1F600}`, "u"}, {`.`, "u"}, {`.b`, "s"}, {`^b`, "m"}, {`b$`, "m"},
		{`\bab`, ""}, {`\Bb`, ""}, {`(?=a)\w`, ""}, {`(?!a)b`, ""}, {`(?<=a)b`, ""},
		{`(?<!a)b`, ""}, {`(a)\1`, ""}, {`(a)?\1b`, ""}, {`\d\s`, ""}, {`\D`, ""},
		{`[\q{abc|d}]`, "v"}, {`[\q{abc|}]x`, "v"}, {`[\q{AB}]`, "iv"}, {`(?i:a)b`, ""},
		{`x*`, ""}, {`(?:)`, ""}, {`$`, ""}, {`\uD83D`, ""}, {`\uDE00`, ""},
		{`\uD83D`, "u"}, {`[\uD800-\uDFFF]`, ""}, {`(?<n>b)c`, ""}, {`b`, "y"},
		{`^b`, ""}, {`^`, "g"}, {`^ab|^c`, ""}, {`(^a|^b)c`, "y"}, {`^b|c`, ""},
	}
	alphabet := []string{"a", "b", "c", "d", "x", "y", "i", "d=", "1", " ", "\n", "é", "É", "ü", "K", "K", "ſ", "😀", "\xed\xa0\xbd", "\xed\xb8\x80"}
	rng := rand.New(rand.NewPCG(1, 2))
	inputs := []string{"", "a", "b"}
	for range 200 {
		var s string
		for range rng.IntN(12) {
			s += alphabet[rng.IntN(len(alphabet))]
		}
		inputs = append(inputs, s)
	}

	for _, p := range patterns {
		re, _, err := compileUncached(p.pattern, p.flags)
		if err != nil {
			t.Fatalf("compile /%s/%s: %v", p.pattern, p.flags, err)
		}
		all, _, _ := compileUncached(p.pattern, p.flags)
		all.prog.start, all.prog.inputStart = startSet{any: true}, false
		for _, in := range inputs {
			u := testUnits(in)
			for start := 0; start <= len(u); start++ {
				got, want := re.FindFrom(u, start), all.FindFrom(u, start)
				if (got == nil) != (want == nil) || got != nil && !slices.Equal(got.Groups, want.Groups) {
					t.Fatalf("/%s/%s on %q from %d: start set gives %+v, every position %+v", p.pattern, p.flags, in, start, got, want)
				}
			}
		}
	}
}

// TestStartSetOfPatterns pins the analysis for a few patterns; "*" stands
// for every ASCII unit.
func TestStartSetOfPatterns(t *testing.T) {
	for _, c := range []struct {
		pattern, flags string
		any, nonASCII  bool
		ascii          string
	}{
		{`id=(\d+)`, "", false, false, "i"},
		{`\bfoo|bar`, "", false, false, "bf"},
		{`(?:a|b?)c`, "", false, false, "abc"},
		{`k`, "i", false, false, "Kk"},
		{`k`, "iu", false, true, "Kk"},
		{`a*`, "", true, true, ""},
		{`(a)\1`, "", false, false, "a"},
		{`\1(a)`, "", false, true, "*"},
		{`(a)|\1b`, "", false, true, "*"},
	} {
		re, _, err := compileUncached(c.pattern, c.flags)
		if err != nil {
			t.Fatal(err)
		}
		s := re.prog.start
		if s.any != c.any {
			t.Errorf("/%s/%s: any %v, want %v", c.pattern, c.flags, s.any, c.any)
			continue
		}
		if c.any {
			continue
		}
		var ascii string
		for b := range 128 {
			if s.ascii[b>>6]&(1<<(b&63)) != 0 {
				ascii += string(rune(b))
			}
		}
		if c.ascii == "*" && len(ascii) == 128 {
			ascii = "*"
		}
		if ascii != c.ascii || s.nonASCII != c.nonASCII {
			t.Errorf("/%s/%s: ascii %q nonASCII %v, want %q %v", c.pattern, c.flags, ascii, s.nonASCII, c.ascii, c.nonASCII)
		}
	}
}
