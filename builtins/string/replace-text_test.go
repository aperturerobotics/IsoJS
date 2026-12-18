package strbuiltin

import (
	"math/rand/v2"
	"testing"
)

// unitReplace is the code unit path replaceText stands in for: the match
// positions, each gap and expanded template, then the tail, with the same
// length cap after each template.
func unitReplace(s, pat, template string, all bool, limit int) (string, replaceResult) {
	subject, needle, tmpl := units(s), units(pat), units(template)
	positions := matchPositions(subject, needle, all)
	if len(positions) == 0 {
		return "", replaceNone
	}
	var out []uint16
	last := 0
	for _, pos := range positions {
		out = append(out, subject[last:pos]...)
		if out = expandReplacement(out, tmpl, needle, pos, subject); len(out) > limit {
			return "", replaceTooLong
		}
		last = pos + len(needle)
	}
	return fromUnits(append(out, subject[last:]...)), replaceDone
}

// TestReplaceTextMatchesUnits checks the ASCII byte splice against the code
// unit path over random subjects, patterns (empty, repeated, non-ASCII) and
// templates full of dollar sequences, for replace and replaceAll and with a
// cap small enough to trip.
func TestReplaceTextMatchesUnits(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	pick := func(alphabet string, n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = alphabet[r.IntN(len(alphabet))]
		}
		return string(b)
	}
	pats := []string{"", "é", "aé"}
	for i := 0; i < 20000; i++ {
		s := pick("ab$", r.IntN(12))
		pat := pick("ab", r.IntN(4))
		if r.IntN(8) == 0 {
			pat = pats[r.IntN(len(pats))]
		}
		template := pick("x$&`'ab", r.IntN(7))
		all, limit := r.IntN(2) == 0, 1<<20
		if r.IntN(4) == 0 {
			limit = r.IntN(20)
		}
		out, gotRes := appendReplaceText(nil, s, pat, template, all, limit)
		got := string(out)
		want, wantRes := unitReplace(s, pat, template, all, limit)
		if got != want || gotRes != wantRes {
			t.Fatalf("appendReplaceText(%q, %q, %q, %v, %d) = %q, %d; want %q, %d", s, pat, template, all, limit, got, gotRes, want, wantRes)
		}
	}
}
