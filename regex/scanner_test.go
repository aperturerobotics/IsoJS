package regex

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// TestScannerMatchesFindFrom checks that one Scanner, finding from every
// start of an input in a shuffled order, reports the same match and groups
// as a fresh FindFrom each time, so no loop, group or backtrack state
// leaks from one Find to the next. It uses patterns with unset, repeated
// and more than three groups.
func TestScannerMatchesFindFrom(t *testing.T) {
	patterns := []struct{ pattern, flags string }{
		{`id=(\d+)`, "g"}, {`(a)|(b)`, ""}, {`(a)?b`, ""}, {`(?:(a)|b)+`, ""},
		{`(a)(b)?(c)?(d)?(x)?`, ""}, {`(a)\1`, ""}, {`(?<n>b)c|(?<n>a)`, "v"},
		{`x*`, ""}, {`b`, "y"}, {`(a+)+b`, ""}, {`.`, "u"}, {`\bab`, ""},
	}
	alphabet := []string{"a", "b", "c", "d", "x", "id=", "1", "23", " ", "😀", "\xed\xa0\xbd"}
	rng := rand.New(rand.NewPCG(7, 8))
	inputs := []string{"", "a", "ab"}
	for range 150 {
		var s string
		for range rng.IntN(14) {
			s += alphabet[rng.IntN(len(alphabet))]
		}
		inputs = append(inputs, s)
	}

	for _, p := range patterns {
		re, _, err := compileUncached(p.pattern, p.flags)
		if err != nil {
			t.Fatalf("compile /%s/%s: %v", p.pattern, p.flags, err)
		}
		for _, in := range inputs {
			u := testUnits(in)
			sc := re.Scan(u)
			for _, start := range rng.Perm(len(u) + 3) {
				start -= 1
				got, want := sc.Find(start), re.FindFrom(u, start)
				if (got == nil) != (want == nil) || got != nil && !slices.Equal(got.Groups, want.Groups) {
					t.Fatalf("/%s/%s on %q from %d: scanner gives %+v, FindFrom %+v", p.pattern, p.flags, in, start, got, want)
				}
			}
			sc.Close()
		}
	}
}
