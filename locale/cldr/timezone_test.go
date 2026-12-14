package cldr

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"testing"
)

// zoneStyles are the test rows' zone style tokens, as CLDR pattern letters.
var zoneStyles = map[string]ZoneStyle{
	"z": ZoneSpecificShort, "zzzz": ZoneSpecificLong,
	"O": ZoneOffsetShort, "OOOO": ZoneOffsetLong,
	"v": ZoneGenericShort, "vvvv": ZoneGenericLong,
}

// TestTimeZoneMatchesICU4X formats every row of testdata/timezone.txt and
// compares the result with ICU4X's: the builder rules with a zone, the glue,
// each zone style's names and fallbacks, and the fixed-offset zone rule.
func TestTimeZoneMatchesICU4X(t *testing.T) {
	f, err := os.Open("testdata/timezone.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	n, bad := 0, 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		row := strings.Split(sc.Text(), "\t")
		tag, spec, style, tz, want := row[0], strings.Fields(row[1]), zoneStyles[row[2]], row[3], row[6]
		off, err1 := strconv.ParseInt(row[4], 10, 32)
		ms, err2 := strconv.ParseInt(row[5], 10, 64)
		if err1 != nil || err2 != nil || style == ZoneNone {
			t.Fatalf("bad row %q", sc.Text())
		}
		n++
		b := dtSpecBuilder(spec)
		b.Zone = style
		got := "ERR build"
		if dtf, err := NewDateTimeFormatter(tag, DateTimePrefs{}, b); err == nil {
			in := DateTimeFromEpochMillis(ms + off*1000)
			in.Zone = NewTimeZoneInfo(tz, int32(off), floorDiv(ms, 1000))
			got = dtf.Format(in)
		} else if err == ErrDatetimeData {
			got = "ERR load"
		} else if err != ErrMissingDateFields && err != ErrInvalidDateFields && err != ErrSuperfluousOptions {
			got = "ERR " + err.Error()
		}
		if got != want {
			if bad++; bad <= 40 {
				t.Errorf("%s [%s] %s %s %d %d = %q; want %q", tag, row[1], row[2], tz, off, ms, got, want)
			}
		}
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

// TestTimeZoneFromIANA checks every name in testdata/timezone_iana.txt maps
// to the zone ICU4X's IanaParser returns.
func TestTimeZoneFromIANA(t *testing.T) {
	b, err := os.ReadFile("testdata/timezone_iana.txt")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for line := range strings.Lines(string(b)) {
		name, want, ok := strings.Cut(strings.TrimSuffix(line, "\n"), "\t")
		if !ok {
			t.Fatalf("bad row %q", line)
		}
		n++
		if got := TimeZoneFromIANA(name); got != want {
			t.Errorf("TimeZoneFromIANA(%q) = %q; want %q", name, got, want)
		}
	}
	if n < 500 {
		t.Fatalf("read %d rows; want the generated set", n)
	}
}
