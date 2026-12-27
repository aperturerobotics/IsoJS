package regex

import (
	"sync"
	"testing"
)

// TestSpareMatcherIsPerSearch checks that searches sharing one Regex, in
// sequence and at once, each see their own subject and fresh group state
// while the program's spare matcher passes between them.
func TestSpareMatcherIsPerSearch(t *testing.T) {
	// A group that took part in one search must read unset in the next.
	re, _, err := Compile(`(a)?b`, "")
	if err != nil {
		t.Fatal(err)
	}
	if m := re.FindFrom(testUnits("ab"), 0); m == nil || !m.Groups[1].Valid {
		t.Fatalf("first search: %+v", m)
	}
	if m := re.FindFrom(testUnits("b"), 0); m == nil || m.Groups[1].Valid {
		t.Fatalf("second search kept the first search's group: %+v", m)
	}

	// Concurrent searches over different subjects report their own offsets.
	re, _, err = Compile(`id=(\d+)`, "g")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for w := range 8 {
		wg.Go(func() {
			text := testUnits(string(rune('a'+w)) + "id=" + string(rune('0'+w)))
			for range 200 {
				m := re.FindFrom(text, 0)
				if m == nil || m.Groups[0].Start != 1 || m.Groups[1].End-m.Groups[1].Start != 1 || text[m.Groups[1].Start] != uint16('0'+w) {
					t.Errorf("worker %d: %+v", w, m)
					return
				}
			}
		})
	}
	wg.Wait()

	// Steady state searches allocate only the returned match.
	text := testUnits("id=42; id=7;")
	allocs := testing.AllocsPerRun(100, func() { re.FindFrom(text, 0) })
	if allocs > 2 {
		t.Fatalf("a search allocates %.0f times, want the match and its groups only", allocs)
	}
}

func BenchmarkLookaround(b *testing.B) {
	re, _, err := Compile(`(?=[a-z]+(\d+))[a-z]+\d+`, "")
	if err != nil {
		b.Fatal(err)
	}
	units := testUnits("___111___222___333___444___555___alpha12___")
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if m := re.FindFrom(units, 0); m == nil || !m.Groups[1].Valid {
			b.Fatal("expected match")
		}
	}
}
