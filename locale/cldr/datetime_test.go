package cldr

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"testing"
)

// dtSpecBuilder reads a test spec's five tokens into a builder: date
// fields, length, alignment, year style and time precision.
func dtSpecBuilder(spec []string) FieldSetBuilder {
	pick := func(tok string, names ...string) uint8 {
		for i, n := range names {
			if n == tok {
				return uint8(i)
			}
		}
		return 0
	}
	b := FieldSetBuilder{
		Date:      DateFields(pick(spec[0], "-", "D", "MD", "YMD", "DE", "MDE", "YMDE", "E", "M", "YM", "Y")),
		Length:    Length(pick(spec[1], "-", "l", "m", "s")),
		Alignment: Alignment(pick(spec[2], "-", "a", "c")),
		YearStyle: YearStyle(pick(spec[3], "-", "a", "f", "e", "n")),
		Time:      TimePrecision(pick(spec[4], "-", "h", "m", "s")),
	}
	if d, ok := strings.CutPrefix(spec[4], "s"); ok && d != "" {
		n, _ := strconv.Atoi(d)
		b.Time = TimeSubsecond + TimePrecision(n)
	}
	return b
}

// TestDateTimeMatchesICU4X formats every row of testdata/datetime.txt and
// compares the result with ICU4X's.
func TestDateTimeMatchesICU4X(t *testing.T) {
	f, err := os.Open("testdata/datetime.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	hcs := map[string]HourCycle{"-": HourCycleNone, "h11": HourCycleH11, "h12": HourCycleH12, "h23": HourCycleH23, "c12": HourCycleClock12, "c24": HourCycleClock24}
	n, bad := 0, 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		row := strings.Split(sc.Text(), "\t")
		tag, hc, spec, want := row[0], hcs[row[1]], strings.Fields(row[2]), row[4]
		ms, err := strconv.ParseInt(row[3], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		n++
		got := "ERR build"
		if dtf, err := NewDateTimeFormatter(tag, DateTimePrefs{HourCycle: hc}, dtSpecBuilder(spec)); err == nil {
			got = dtf.Format(DateTimeFromEpochMillis(ms))
		} else if err != ErrMissingDateFields && err != ErrInvalidDateFields && err != ErrSuperfluousOptions {
			got = "ERR " + err.Error()
		}
		if got != want {
			if bad++; bad <= 40 {
				t.Errorf("%s %s [%s] %d = %q; want %q", tag, row[1], row[2], ms, got, want)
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
