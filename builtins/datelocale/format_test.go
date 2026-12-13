package datelocale

import (
	"math"
	"testing"
	"time"
)

// The expectations below are psychoscript 0.9.0's output for the same
// options, recorded with conformance/psychoscript's runner.

func TestFormatMatchesPsychoscript(t *testing.T) {
	mid := float64(time.Date(2024, 7, 15, 0, 30, 5, 67_000_000, time.UTC).UnixMilli())
	bce := float64(time.Date(-4, 3, 1, 0, 0, 0, 0, time.UTC).UnixMilli())
	bc100 := float64(time.Date(-99, 7, 4, 0, 0, 0, 0, time.UTC).UnixMilli())
	tru, fls := true, false
	cases := []struct {
		name string
		ts   float64
		o    DateOptions
		want string
	}{
		{"2y_gregorian", bce, DateOptions{Kind: KindDate, Year: DigitsTwoDigit}, "05"},
		{"2y_iso", bce, DateOptions{Kind: KindDate, Year: DigitsTwoDigit, Calendar: strPtr("iso8601")}, "05"},
		{"2y_unknown_calendar", bce, DateOptions{Kind: KindDate, Year: DigitsTwoDigit, Calendar: strPtr("unknown-cal")}, "05"},
		{"2y_buddhist", bce, DateOptions{Kind: KindDate, Year: DigitsTwoDigit, Calendar: strPtr("buddhist")}, "539 BE"},
		{"2y_hebrew", bce, DateOptions{Kind: KindDate, Year: DigitsTwoDigit, Calendar: strPtr("hebrew")}, "3756"},
		{"2y_era", testInstant, DateOptions{Year: DigitsTwoDigit, Era: WidthShort}, "2024 AD"},
		{"full", testInstant, DateOptions{DateStyle: StyleFull}, "Monday, July 15, 2024"},
		{"short", testInstant, DateOptions{DateStyle: StyleShort}, "7/15/24"},
		{"time_short", testInstant, DateOptions{TimeStyle: StyleShort}, "2:05 PM"},
		{"long_short", testInstant, DateOptions{DateStyle: StyleLong, TimeStyle: StyleShort}, "July 15, 2024 at 2:05 PM"},
		{"medium_medium", testInstant, DateOptions{DateStyle: StyleMedium, TimeStyle: StyleMedium}, "Jul 15, 2024, 2:05:09 PM"},
		{"weekday_narrow", testInstant, DateOptions{Weekday: WidthNarrow}, "Mon"},
		{"month_2digit", testInstant, DateOptions{Month: MonthTwoDigit}, "07"},
		{"year_month", testInstant, DateOptions{Year: DigitsNumeric, Month: MonthLong}, "July 2024"},
		{"ymd_2digit", testInstant, DateOptions{Year: DigitsTwoDigit, Month: MonthTwoDigit, Day: DigitsTwoDigit}, "07/15/24"},
		{"day_weekday", testInstant, DateOptions{Weekday: WidthShort, Day: DigitsNumeric}, "15 Mon"},
		{"ymde", testInstant, DateOptions{Weekday: WidthLong, Year: DigitsNumeric, Month: MonthLong, Day: DigitsNumeric}, "Monday, July 15, 2024"},
		{"era_ymd", testInstant, DateOptions{Era: WidthShort, Year: DigitsNumeric, Month: MonthNumeric, Day: DigitsNumeric}, "7/15/2024 AD"},
		{"bc_long", bc100, DateOptions{Era: WidthLong, Year: DigitsNumeric, Month: MonthLong, Day: DigitsNumeric}, "July 4, 100 BC"},
		{"bc_year", bc100, DateOptions{Year: DigitsNumeric}, "100"},
		{"period_widened_by_time", testInstant, DateOptions{Year: DigitsNumeric, Hour: DigitsNumeric}, "Jul 15, 2024, 2 PM"},
		{"hour_2digit", testInstant, DateOptions{Hour: DigitsTwoDigit, Minute: DigitsTwoDigit}, "02:05 PM"},
		{"h11", mid, DateOptions{Hour: DigitsNumeric, Minute: DigitsNumeric, HourCycle: HourCycleH11}, "0:30 AM"},
		{"h24", mid, DateOptions{Hour: DigitsNumeric, Minute: DigitsNumeric, HourCycle: HourCycleH24}, "00:30"},
		{"hour12_true", mid, DateOptions{Hour: DigitsNumeric, Minute: DigitsNumeric, Hour12: &tru, HourCycle: HourCycleH23}, "12:30 AM"},
		{"hour12_false", mid, DateOptions{Hour: DigitsNumeric, Minute: DigitsNumeric, Hour12: &fls, HourCycle: HourCycleH11}, "00:30"},
		{"day_period", testInstant, DateOptions{DayPeriod: WidthShort}, "2 PM"},
		{"frac2", mid, DateOptions{Second: DigitsNumeric, FractionalSecondDigits: 2, HourCycle: HourCycleH23}, "00:30:05.06"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := tc.o
			o.TimeZone = strPtr("UTC")
			if got := mustFormat(t, tc.ts, &o); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}

	// Locales, digits and calendars from the tag.
	for tag, want := range map[string]string{
		"de-DE":             "15.07.2024, 14:05:09",
		"ar-EG":             "١٥‏/٧‏/٢٠٢٤، ٢:٠٥:٠٩ م",
		"he-IL-u-ca-hebrew": "ט׳ בתמוז ה׳תשפ״ד, 14:05:09",
		"zh-u-ca-chinese":   "2024年六月10 14:05:09",
	} {
		if got, err := Format(testInstant, []string{tag}, &DateOptions{TimeZone: strPtr("UTC"), Year: DigitsNumeric, Month: MonthNumeric, Day: DigitsNumeric, Hour: DigitsNumeric, Minute: DigitsTwoDigit, Second: DigitsTwoDigit}); err != nil || got != want {
			t.Errorf("%s = (%q, %v), want %q", tag, got, err, want)
		}
	}
}

func TestFormatInvalid(t *testing.T) {
	for _, ts := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if got, err := Format(ts, nil, &DateOptions{}); err != nil || got != "Invalid Date" {
			t.Errorf("Format(%v) = (%q, %v)", ts, got, err)
		}
	}
	if _, err := Format(0, nil, &DateOptions{TimeZone: strPtr("Mars/Olympus")}); err == nil {
		t.Errorf("Format with an unknown zone should fail")
	}
}

func TestParseTimeZone(t *testing.T) {
	at := func(m time.Month) time.Time { return time.Date(2021, m, 15, 12, 0, 0, 0, time.UTC) }
	good := []struct {
		in       string
		jan, jul int
	}{
		{"UTC", 0, 0}, {"utc", 0, 0}, {"UTC+02:00", -7200, -7200},
		{"America/New_York", -5 * 3600, -4 * 3600}, {":America/New_York", -5 * 3600, -4 * 3600},
		{"EST5", -5 * 3600, -5 * 3600}, {"A5", -5 * 3600, -5 * 3600}, {" EST5 ", -5 * 3600, -5 * 3600},
		{"<+0530>-5:30", 19800, 19800}, {"XYZ24:59:59", -89999, -89999},
		{"PST8PDT,M3.2.0,M11.1.0", -8 * 3600, -7 * 3600},
		{"AAA3BBB,M3.2.0/2,M10.5.0/3", -3 * 3600, -2 * 3600},
		{"AAA-10BBB,J60,J300", 10 * 3600, 11 * 3600},
		{"AAA-1BBB-2,59/1:30,300", 3600, 7200},
	}
	for _, tc := range good {
		loc, err := parseTimeZone(tc.in)
		if err != nil {
			t.Errorf("parseTimeZone(%q): %v", tc.in, err)
			continue
		}
		_, jan := at(time.January).In(loc).Zone()
		_, jul := at(time.July).In(loc).Zone()
		if jan != tc.jan || jul != tc.jul {
			t.Errorf("parseTimeZone(%q) offsets = %d, %d; want %d, %d", tc.in, jan, jul, tc.jan, tc.jul)
		}
	}
	for _, bad := range []string{"", "Z", "+05:30", "Local", "America", "Mars/Olympus", "ABCDEFGH5", "XYZ-25", "XYZ5:60", "AAA3BBB", "AAA3BBB,M13.1.0,M1.1.0", "AAA3BBB,J0,J5", "AAA3BBB,M3.2.0/25,M11.1.0"} {
		if _, err := parseTimeZone(bad); err == nil {
			t.Errorf("parseTimeZone(%q) should fail", bad)
		}
	}
}

func TestFormatClocks(t *testing.T) {
	hm := func() *DateOptions {
		return &DateOptions{Hour: DigitsTwoDigit, Minute: DigitsTwoDigit, HourCycle: HourCycleH23}
	}
	for _, tc := range []struct {
		offsetMs float64
		want     string
	}{{0, "14:05"}, {5.5 * 3600 * 1000, "19:35"}, {-4 * 3600 * 1000, "10:05"}, {19 * 3600 * 1000, "14:05"}} {
		if got, err := FormatWithClock(testInstant, []string{"en-GB"}, hm(), fixedClock{offsetMs: tc.offsetMs}); err != nil || got != tc.want {
			t.Errorf("clock %v = (%q, %v), want %q", tc.offsetMs, got, err, tc.want)
		}
	}
	// An explicit timeZone wins over the clock.
	o := hm()
	o.TimeZone = strPtr("America/New_York")
	if got, err := FormatWithClock(testInstant, nil, o, fixedClock{offsetMs: 3600 * 1000}); err != nil || got != "10:05" {
		t.Errorf("timeZone over clock = (%q, %v)", got, err)
	}
}
