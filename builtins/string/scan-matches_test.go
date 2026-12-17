package strbuiltin

import (
	"slices"
	"testing"

	"github.com/aperturerobotics/isojs/regex"
	jsvm "github.com/aperturerobotics/isojs/vm"
)

// TestScanMatchesMatchesFindLoop checks that scanMatches finds the same
// matches as the loop of exec calls it replaced: FindIn from each match's
// end, one unit or code point on after an empty match, stopping at the first
// miss or at a sticky match that does not start where the search did.
func TestScanMatchesMatchesFindLoop(t *testing.T) {
	subjects := []string{"", "abc", "aaa", "the quick brown fox", "x😀y😀", "a\U0001F600b", "héllo wörld", "abab"}
	patterns := []struct{ src, flags string }{
		{"a", "g"}, {"(a)(b)?", "g"}, {"(?<x>o)", "g"}, {"x*", "g"}, {"x*", "gu"}, {"(?:)", "gu"},
		{"b", "gy"}, {".", "gu"}, {"(?<p>l)(l)?", "g"}, {"$", "gm"}, {"^", "gm"}, {"(a)|(b)|(c)|(d)", "g"},
	}
	v := jsvm.New(jsvm.RunHost{}, jsvm.Limits{}, jsvm.NewStrings())
	for _, p := range patterns {
		re, _, err := regex.Compile(p.src, p.flags)
		if err != nil {
			t.Fatal(err)
		}
		sticky, full := slices.Contains([]byte(p.flags), 'y'), slices.Contains([]byte(p.flags), 'u')
		for _, s := range subjects {
			sub := liveSubject(v, jsvm.UndefVal(), s)
			var want [][]Range
			var names []string
			for start := 0; start <= sub.len(); {
				m, ok := re.FindIn(sub.units, start, nil)
				if !ok || sticky && m.Start() != start {
					break
				}
				want, names = append(want, slices.Clone(m.Groups)), m.NamedOrder
				start = m.End()
				if m.Start() == m.End() {
					start = sub.advance(start, full)
				}
			}
			got, err := scanMatches(v, sub, re, sticky, full)
			if err != nil {
				t.Fatal(err)
			}
			if got.len() != len(want) {
				t.Fatalf("/%s/%s on %q: %d matches, want %d", p.src, p.flags, s, got.len(), len(want))
			}
			for i, w := range want {
				m := got.at(i)
				if !slices.Equal(m.Groups, w) || !slices.Equal(m.NamedOrder, names) {
					t.Fatalf("/%s/%s on %q match %d: %v, want %v", p.src, p.flags, s, i, m.Groups, w)
				}
			}
		}
	}
}
