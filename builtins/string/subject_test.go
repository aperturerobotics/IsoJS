package strbuiltin

import (
	"slices"
	"strings"
	"testing"
	"unsafe"

	jsvm "github.com/aperturerobotics/isojs/vm"
)

// TestLiveSubjectUnitsMatchText checks that a subject built from a string
// value has the units and ASCII flag widening its text gives, that a short
// ASCII text keeps no units, that a second subject of the same string reuses
// the cached units, and that a subject does not evict the units a unit read
// cached for another string.
func TestLiveSubjectUnitsMatchText(t *testing.T) {
	// Each text's subject matches the one widened from its text, ASCII,
	// non ASCII and a lone surrogate alike.
	v := jsvm.New(jsvm.RunHost{}, jsvm.Limits{}, jsvm.NewStrings())
	for _, s := range []string{"", "abc", "héllo wörld", "a\xed\xa0\x80b", "😀x"} {
		x := lstr(v, s)
		got, want := liveSubject(v, x, s), liveSubject(v, jsvm.UndefVal(), s)
		if !slices.Equal(got.units, want.units) || got.ascii != want.ascii {
			t.Fatalf("liveSubject(%q) = %v ascii %v, want %v ascii %v", s, got.units, got.ascii, want.units, want.ascii)
		}
	}

	// A short ASCII text keeps no units, which the matcher widens itself,
	// while a longer one is decoded.
	short, wide := lstr(v, "plain ascii"), strings.Repeat("a", shortSubject+1)
	if sub := liveSubject(v, short, "plain ascii"); sub.units != nil || !sub.ascii || sub.len() != len("plain ascii") {
		t.Fatalf("short ASCII subject has units %v ascii %v len %d", sub.units, sub.ascii, sub.len())
	}
	if sub := liveSubject(v, lstr(v, wide), wide); len(sub.units) != len(wide) || !sub.ascii {
		t.Fatalf("long ASCII subject has %d units ascii %v", len(sub.units), sub.ascii)
	}

	// A long string's units are decoded once across subjects, and a match on
	// another string keeps the units a unit read cached.
	long, token := lstr(v, "λόγος and more text"), lstr(v, "x")
	read := v.Atoms.Units(long.Str())
	liveSubject(v, token, "x")
	if unsafe.SliceData(v.Atoms.Units(long.Str())) != unsafe.SliceData(read) {
		t.Fatalf("regular expression subjects evicted the unit read cache")
	}
	a := liveSubject(v, long, "λόγος and more text").units
	if b := liveSubject(v, long, "λόγος and more text").units; unsafe.SliceData(a) != unsafe.SliceData(b) {
		t.Fatalf("two subjects of one string decoded its units twice")
	}
}
