package regex

import "testing"

func TestASCIIPrefixAndCaptureCleanup(t *testing.T) {
	// Exercise exact ASCII prefix search with failed attempts that write captures
	// before backtracking, ensuring groups from a failed attempt never leak.
	re, _, err := Compile(`id=(?:([a-z]+):)?(\d+)!`, "g")
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	text := "id=abc:nope; id=99!; id=xyz:42!"
	sc := re.ScanASCII(text)
	defer sc.Close()

	// First match has no optional group 1; it must not inherit "abc" from the failed attempt.
	m1, ok := sc.Find(0, nil)
	if !ok {
		t.Fatalf("expected first match")
	}
	if got := text[m1.Groups[0].Start:m1.Groups[0].End]; got != "id=99!" {
		t.Fatalf("match 1 = %q, want %q", got, "id=99!")
	}
	if m1.Groups[1].Valid {
		t.Fatalf("match 1 group 1 leaked from failed attempt: %+v", m1.Groups[1])
	}
	if got := text[m1.Groups[2].Start:m1.Groups[2].End]; got != "99" {
		t.Fatalf("match 1 group 2 = %q, want %q", got, "99")
	}

	// Second match captures both groups cleanly.
	m2, ok := sc.Find(m1.End(), nil)
	if !ok {
		t.Fatalf("expected second match")
	}
	if got := text[m2.Groups[1].Start:m2.Groups[1].End]; got != "xyz" {
		t.Fatalf("match 2 group 1 = %q, want %q", got, "xyz")
	}
	if got := text[m2.Groups[2].Start:m2.Groups[2].End]; got != "42" {
		t.Fatalf("match 2 group 2 = %q, want %q", got, "42")
	}
}

func TestASCIIPrefixStickyAndPureLiteral(t *testing.T) {
	// Verify pure literal prefix fast path in both unanchored and sticky modes.
	re, _, err := Compile("needle", "g")
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	m, ok := re.FindInASCII("hay needle hay", 0, nil)
	if !ok || m.Start() != 4 || m.End() != 10 {
		t.Fatalf("FindInASCII = (%+v, %v), want [4,10)", m, ok)
	}

	// Verify sticky prefix check rejects non-matching offsets and matches at exact offset.
	reSticky, _, err := Compile("needle", "y")
	if err != nil {
		t.Fatalf("Compile sticky: %v", err)
	}
	if _, ok := reSticky.FindInASCII("hay needle", 0, nil); ok {
		t.Fatalf("sticky match unexpectedly succeeded at offset 0")
	}
	m, ok = reSticky.FindInASCII("hay needle", 4, nil)
	if !ok || m.Start() != 4 || m.End() != 10 {
		t.Fatalf("sticky FindInASCII at 4 = (%+v, %v), want [4,10)", m, ok)
	}
}
