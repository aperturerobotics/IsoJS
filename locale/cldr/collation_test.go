package cldr

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"testing"
)

// readRows returns the tab-separated rows of a testdata file.
func readRows(t *testing.T, name string) [][]string {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var rows [][]string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		rows = append(rows, strings.Split(sc.Text(), "\t"))
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return rows
}

// TestFallbackScriptMatchesICU4X compares script-priority fallback chains
// with the chains ICU4X walked.
func TestFallbackScriptMatchesICU4X(t *testing.T) {
	rows := readRows(t, "fallback_script.txt")
	for _, r := range rows {
		l, _ := ParseLocale(r[0])
		var got []string
		FallbackScript(l, func(c Locale) bool {
			got = append(got, c.String())
			return len(got) < 20
		})
		if g := strings.Join(got, " "); g != r[1] {
			t.Errorf("FallbackScript(%q) = %s; want %s", r[0], g, r[1])
		}
	}
	if len(rows) < 500 {
		t.Fatalf("read %d tags; want the generated set", len(rows))
	}
}

// TestCollationLookupMatchesICU4X compares the metadata bits and the data
// keys each locale's collator loads with those ICU4X loaded.
func TestCollationLookupMatchesICU4X(t *testing.T) {
	rows := readRows(t, "collation_lookup.txt")
	orDash := func(s string) string {
		if s == "" {
			return "-"
		}
		return s
	}
	for _, r := range rows {
		ld, err := loadCollation(collation(), ParseCollatorPrefs(r[0]))
		dia := orDash(ld.diacriticsKey)
		if err != nil {
			dia = "error"
		}
		got := strings.Join([]string{strconv.FormatUint(uint64(ld.metadata), 10), ld.metaKey, orDash(ld.tailKey), dia, orDash(ld.reorderKey)}, "\t")
		if want := strings.Join(r[1:], "\t"); got != want {
			t.Errorf("%s: got %s; want %s", r[0], got, want)
		}
	}
	if len(rows) < 500 {
		t.Fatalf("read %d tags; want the generated set", len(rows))
	}
}

// parseUnits reads "."-joined hex UTF-16 units.
func parseUnits(t *testing.T, s string) []uint16 {
	if s == "" {
		return nil
	}
	var out []uint16
	for _, h := range strings.Split(s, ".") {
		v, err := strconv.ParseUint(h, 16, 16)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, uint16(v))
	}
	return out
}

// TestCollatorCompareMatchesICU4X compares string pairs under random
// locales and options with ICU4X's order. The code's four characters are
// strength, case level, alternate handling and max variable, "-" unset.
func TestCollatorCompareMatchesICU4X(t *testing.T) {
	rows := readRows(t, "collation_compare.txt")
	fails := 0
	for _, r := range rows {
		code := r[1]
		o := CollatorOptions{
			Strength:    Strength(strings.IndexByte("-pstqi", code[0])),
			CaseLevel:   CaseLevel(strings.IndexByte("-01", code[1])),
			Alternate:   AlternateHandling(strings.IndexByte("-ns", code[2])),
			MaxVariable: MaxVariable(strings.IndexByte("-0123", code[3])),
		}
		c, err := NewCollator(ParseCollatorPrefs(r[0]), o)
		if err != nil {
			continue
		}
		want, _ := strconv.Atoi(r[4])
		if got := c.Compare(parseUnits(t, r[2]), parseUnits(t, r[3])); got != want {
			t.Errorf("%s %s %s vs %s = %d; want %d", r[0], code, r[2], r[3], got, want)
			if fails++; fails > 30 {
				t.Fatal("too many failures")
			}
		}
	}
	if len(rows) < 10000 {
		t.Fatalf("read %d rows; want the generated set", len(rows))
	}
}

// TestComparisonRelease checks that a pooled comparison refers to no string
// or collator, keeps the room of small lists, and drops large ones whichever
// list grew.
func TestComparisonRelease(t *testing.T) {
	// used is a comparison that has read a string.
	c, err := NewCollator(ParseCollatorPrefs("de"), CollatorOptions{})
	if err != nil {
		t.Fatal(err)
	}
	used := func() *comparison {
		b := &comparison{leftCEs: make([]uint64, 8)}
		for _, e := range []*elements{&b.left, &b.right} {
			e.pending, e.upcoming = make([]uint64, 8), make([]charInfo, 8)
			e.reset([]uint16{'a'}, c)
		}
		return b
	}

	// It keeps only its lists' room.
	b := used()
	b.release()
	for _, e := range []*elements{&b.left, &b.right} {
		if e.src != nil || e.tables != nil || e.root != nil || e.tailoring != nil || e.diacritics != nil {
			t.Error("release kept a string or the collator's data")
		}
		if cap(e.pending) != 8 || cap(e.upcoming) != 8 {
			t.Error("release dropped small queues")
		}
	}

	// Any one list past the limit drops them all.
	for i, grow := range []func(*comparison){
		func(b *comparison) { b.rightCEs = make([]uint64, comparisonMax) },
		func(b *comparison) { b.left.pending = make([]uint64, comparisonMax) },
		func(b *comparison) { b.right.upcoming = make([]charInfo, comparisonMax) },
	} {
		b := used()
		grow(b)
		b.release()
		if b.leftCEs != nil || b.rightCEs != nil || b.left.room()+b.right.room() != 0 {
			t.Errorf("case %d: release kept lists past comparisonMax", i)
		}
	}
}
