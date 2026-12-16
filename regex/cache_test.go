package regex

import (
	"strconv"
	"strings"
	"sync"
	"testing"
)

// TestCompileCache checks that Compile shares a recent compile, keeps at most
// two generations, skips long patterns, and never caches a failure.
func TestCompileCache(t *testing.T) {
	// A repeated compile returns the same Regex and canonical flags.
	a, fa, err := Compile(`cache-test-(\d+)`, "gi")
	if err != nil {
		t.Fatal(err)
	}
	b, fb, _ := Compile(`cache-test-(\d+)`, "gi")
	if a != b || fa != "gi" || fb != "gi" {
		t.Fatalf("repeat compile: %p %q, %p %q", a, fa, b, fb)
	}

	// Filling two generations evicts the first entry.
	for i := range 2 * cacheGenLen {
		if _, _, err := Compile("cache-fill-"+strconv.Itoa(i), ""); err != nil {
			t.Fatal(err)
		}
	}
	if c, _, _ := Compile(`cache-test-(\d+)`, "gi"); c == a {
		t.Fatal("entry survived two full generations")
	}
	compiled.mu.Lock()
	n := len(compiled.cur) + len(compiled.old)
	compiled.mu.Unlock()
	if n > 2*cacheGenLen {
		t.Fatalf("cache holds %d entries, bound %d", n, 2*cacheGenLen)
	}

	// A long pattern compiles afresh each time, and a failure is not kept.
	long := strings.Repeat("a", cachePatternMax+1)
	l1, _, _ := Compile(long, "")
	l2, _, _ := Compile(long, "")
	if l1 == l2 {
		t.Fatal("long pattern was cached")
	}
	if _, _, err := Compile("(", ""); err == nil {
		t.Fatal("unbalanced pattern compiled")
	}
	if _, _, err := Compile("(", ""); err == nil {
		t.Fatal("unbalanced pattern compiled from cache")
	}
}

// TestCompileCacheShared runs searches through one cached Regex from many
// goroutines; run it under -race.
func TestCompileCacheShared(t *testing.T) {
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 200 {
				re, _, err := Compile(`(?<w>[a-z]+)(\d+)`, "")
				if err != nil {
					t.Error(err)
					return
				}
				s := "xx" + strconv.Itoa(g*1000+i)
				units := make([]uint16, len(s))
				for j := range s {
					units[j] = uint16(s[j])
				}
				if m := re.FindFrom(units, 0); m == nil || m.NamedMap["w"][0] != 1 {
					t.Errorf("no match in %q", s)
					return
				}
			}
		}()
	}
	wg.Wait()
}
