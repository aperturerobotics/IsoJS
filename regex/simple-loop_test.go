package regex

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// TestSimpleLoopMatchesGeneralLoop checks that a program running its one
// element loops through opSimpleLoop finds the same match, groups included,
// as the same program with every opSimpleLoop turned into a jump to the
// general loop behind it. Inputs mix ASCII, other BMP text, surrogate pairs
// and lone surrogates, and every start offset is tried, so a search can
// begin between the halves of a pair.
func TestSimpleLoopMatchesGeneralLoop(t *testing.T) {
	patterns := []struct{ pattern, flags string }{
		{`id=(\d+)`, "g"}, {`\d+`, ""}, {`a*b`, ""}, {`a+b`, ""}, {`a{2,4}`, ""},
		{`a{0,2}c`, ""}, {`x{3}`, ""}, {`[^a]*a`, ""}, {`.*b`, ""}, {`.+`, "s"},
		{`.*`, "u"}, {`.+b`, "su"}, {`\D+`, ""}, {`\w+\s*`, ""}, {`[a-c]{1,2}c`, ""},
		{`(a*)b`, ""}, {`(?:a+)+b`, ""}, {`a*?b`, ""}, {`(?:ab)*a`, ""},
		{`(?<=a+)b`, ""}, {`(?<=\d{1,2})x`, ""}, {`(?<!b*)a`, ""}, {`(?=a*b)a`, ""},
		{`k+`, "i"}, {`k+`, "iu"}, {`s*x`, "iu"}, {`é+ü`, ""}, {`[é-ü]*`, "u"},
		{`😀+`, "u"}, {`[😀a]+`, "u"}, {`[^x]+x`, "u"}, {`[^x]*`, ""}, {`\uD83D+`, ""},
		{`\uD83D+`, "u"}, {`\uDE00*a`, "u"}, {`[\uD800-\uDFFF]+`, ""},
		{`[\uD800-\uDFFF]+`, "u"}, {`[\q{abc|d}]+`, "v"}, {`[\q{a}b]+`, "v"},
		{`^a*$`, "m"}, {`\ba+\b`, ""}, {`(a)\1*`, ""},
	}
	alphabet := []string{"a", "b", "c", "d", "x", "k", "s", "K", "ſ", "1", "23", " ", "\n", "é", "ü", "😀", "\xed\xa0\xbd", "\xed\xb8\x80"}
	rng := rand.New(rand.NewPCG(3, 4))
	inputs := []string{"", "a", "aaab", "😀😀b"}
	for range 300 {
		var s string
		for range rng.IntN(14) {
			s += alphabet[rng.IntN(len(alphabet))]
		}
		inputs = append(inputs, s)
	}

	simple := 0
	for _, p := range patterns {
		// Build the program and its twin without simple loops.
		re, _, err := compileUncached(p.pattern, p.flags)
		if err != nil {
			t.Fatalf("compile /%s/%s: %v", p.pattern, p.flags, err)
		}
		general, _, _ := compileUncached(p.pattern, p.flags)
		for i, in := range general.prog.insns {
			if in.op == opSimpleLoop {
				general.prog.insns[i] = insn{op: opJump, target: i + 1}
				simple++
			}
		}

		// Compare the two at every start of every input.
		for _, in := range inputs {
			u := testUnits(in)
			for start := 0; start <= len(u); start++ {
				got, want := re.FindFrom(u, start), general.FindFrom(u, start)
				if (got == nil) != (want == nil) || got != nil && !slices.Equal(got.Groups, want.Groups) {
					t.Fatalf("/%s/%s on %q from %d: simple loop gives %+v, general loop %+v", p.pattern, p.flags, in, start, got, want)
				}
			}
		}
	}
	if simple < 30 {
		t.Fatalf("only %d simple loops emitted; the patterns no longer exercise them", simple)
	}
}

// TestBracketASCIIMembers checks that each bracket's ASCII bitmap agrees
// with its interval search, invert applied, for every code point below 128.
func TestBracketASCIIMembers(t *testing.T) {
	brackets := 0
	for _, p := range []struct{ pattern, flags string }{
		{`[a-c]`, ""}, {`[^a]`, ""}, {`\d`, ""}, {`\D`, ""}, {`\w`, ""}, {`\W`, "u"},
		{`[^\s]`, ""}, {`[^\x00-\x7f]`, ""}, {`[k]`, "iu"}, {`[^é]`, "u"},
	} {
		re, _, err := compileUncached(p.pattern, p.flags)
		if err != nil {
			t.Fatalf("compile /%s/%s: %v", p.pattern, p.flags, err)
		}
		for _, in := range re.prog.insns {
			if in.op != opBracket {
				continue
			}
			brackets++
			for c := uint32(0); c < 128; c++ {
				if got, want := in.ascii[c>>6]&(1<<(c&63)) != 0, in.cps.contains(c) != in.invert; got != want {
					t.Fatalf("/%s/%s: U+%04X in bitmap %v, interval search %v", p.pattern, p.flags, c, got, want)
				}
			}
		}
	}
	if brackets < 8 {
		t.Fatalf("only %d brackets emitted", brackets)
	}
}
