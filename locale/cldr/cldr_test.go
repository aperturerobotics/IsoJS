package cldr

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
)

// TestFallbackMatchesICU4X walks the fallback chain of every tag in
// testdata/fallback.txt and compares it with the chain ICU4X walked.
func TestFallbackMatchesICU4X(t *testing.T) {
	f, err := os.Open("testdata/fallback.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	n := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		tag, want, _ := strings.Cut(sc.Text(), "\t")
		l, _ := ParseLocale(tag)
		var got []string
		Fallback(l, func(c Locale) bool {
			got = append(got, c.String())
			return len(got) < 20
		})
		if g := strings.Join(got, " "); g != want {
			t.Errorf("Fallback(%q) = %s; want %s", tag, g, want)
		}
		n++
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if n < 500 {
		t.Fatalf("read %d tags; want the generated set", n)
	}
}

// TestParseLocale checks the subdivision, variant and numbering system rules.
func TestParseLocale(t *testing.T) {
	cases := []struct {
		tag, want, nu string
	}{
		{"EN-latn-us", "en-Latn-US", ""},
		{"en-u-sd-gbsct", "en-GB-u-sd-gbsct", ""},
		{"en-US-u-sd-gbsct", "en-US", ""},
		{"ca-ES-valencia-fonipa", "ca-ES-valencia", ""},
		{"ar-EG-u-ca-islamic-nu-latn", "ar-EG", "latn"},
		{"en-x-u-nu-thai", "en", ""},
		{"root", "und", ""},
	}
	for _, c := range cases {
		l, nu := ParseLocale(c.tag)
		if l.String() != c.want || nu != c.nu {
			t.Errorf("ParseLocale(%q) = %s, %q; want %s, %q", c.tag, l, nu, c.want, c.nu)
		}
	}
}

// TestCalendarMatchesICU4X converts every rata die in testdata/calendar.txt
// to each calendar and compares the fields with ICU4X's.
func TestCalendarMatchesICU4X(t *testing.T) {
	f, err := os.Open("testdata/calendar.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	n, bad := 0, 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		cal, rest, _ := strings.Cut(sc.Text(), "\t")
		rdText, want, _ := strings.Cut(rest, "\t")
		c, ok := CalendarByName(cal)
		if !ok {
			t.Fatalf("unknown calendar %q", cal)
		}
		rd, err := strconv.ParseInt(rdText, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		if got := calendarRow(c.FromRataDie(rd)); got != want {
			if bad++; bad <= 30 {
				t.Errorf("%s %d = %s; want %s", cal, rd, got, want)
			}
		}
		n++
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if bad > 0 {
		t.Errorf("%d of %d rows differ", bad, n)
	}
	if n < 10000 {
		t.Fatalf("read %d rows; want the generated set", n)
	}
}

// calendarRow writes d as testdata/calendar.txt does.
func calendarRow(d CalendarDate) string {
	year := fmt.Sprintf("era:%s:%d:%d:%d:%d", d.Era, d.EraIndex, d.Year, d.ExtendedYear, d.Ambiguity)
	if d.Cyclic {
		year = fmt.Sprintf("cyclic:%d:%d", d.Year, d.RelatedISO)
	}
	return fmt.Sprintf("%s\t%d:%d:%c\t%d\t%d\t%d", year, d.Ordinal, d.Month, "NLB"[d.Leap], d.Day, d.DayOfYear, d.Weekday)
}

// TestCalendarResolveMatchesICU4X resolves the calendar of every tag in
// testdata/calendar_resolve.txt and compares it with ICU4X's.
func TestCalendarResolveMatchesICU4X(t *testing.T) {
	data, err := os.ReadFile("testdata/calendar_resolve.txt")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for line := range strings.Lines(string(data)) {
		tag, want, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "\t")
		if got := ParseCalendarPrefs(tag).Resolve().String(); got != want {
			t.Errorf("%s resolves to %s; want %s", tag, got, want)
		}
		n++
	}
	if n < 1000 {
		t.Fatalf("read %d rows; want the generated set", n)
	}
}
