package datelocale

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"
)

func strPtr(s string) *string     { return &s }
func boolPtr(b bool) *bool        { return &b }
func floatPtr(f float64) *float64 { return &f }

type fixedClock struct{ offsetMs float64 }

func (c fixedClock) UTCOffsetMs(float64) float64 { return c.offsetMs }

func TestLocaleOfValidation(t *testing.T) {
	// Empty tags resolve to DefaultLocale; multiple valid tags pick the first.
	if got, err := LocaleOf(nil); err != nil || got != DefaultLocale {
		t.Fatalf("LocaleOf(nil) = (%q, %v), want (%q, nil)", got, err, DefaultLocale)
	}
	if got, err := LocaleOf([]string{"fr-CA", "de-DE"}); err != nil || got != "fr-CA" {
		t.Fatalf("LocaleOf([fr-CA, de-DE]) = (%q, %v), want (fr-CA, nil)", got, err)
	}
	if got, err := LocaleOf([]string{"en-US-u-ca-gregory-hc-h23"}); err != nil || got != "en-US-u-ca-gregory-hc-h23" {
		t.Fatalf("LocaleOf(extension) = (%q, %v)", got, err)
	}

	// Any invalid tag in the list rejects with RangeError even if the first is valid.
	for _, bad := range [][]string{{"invalid_tag"}, {"en-US", "123"}, {"en-"}, {"en-u-ca-gregory-u-hc-h12"}} {
		_, err := LocaleOf(bad)
		var de *DateError
		if !errors.As(err, &de) || de.Kind != ErrRange {
			t.Errorf("LocaleOf(%v) err = %v, want RangeError", bad, err)
		}
	}
}

func TestResolveValidationOrderAndErrors(t *testing.T) {
	// Bad locale or timeZone throws RangeError even for NaN timestamps.
	_, err := Resolve(math.NaN(), &Request{Kind: KindDateTime, Tags: []string{"bad_tag"}}, true)
	var de *DateError
	if !errors.As(err, &de) || de.Kind != ErrRange {
		t.Fatalf("expected RangeError for bad locale on NaN, got %v", err)
	}

	_, err = Resolve(math.NaN(), &Request{
		Kind:    KindDateTime,
		Options: Options{TimeZone: strPtr("Mars/Olympus")},
	}, true)
	if !errors.As(err, &de) || de.Kind != ErrRange {
		t.Fatalf("expected RangeError for bad timeZone on NaN, got %v", err)
	}

	// With zoneData=false, timeZone validation is deferred and NaN returns (nil, nil).
	resolved, err := Resolve(math.NaN(), &Request{
		Kind:    KindDateTime,
		Options: Options{TimeZone: strPtr("Mars/Olympus")},
	}, false)
	if err != nil || resolved != nil {
		t.Fatalf("Resolve(NaN, zoneData=false) = (%v, %v), want (nil, nil)", resolved, err)
	}

	// hour12 wins over hourCycle, ignoring an invalid hourCycle string.
	resolved, err = Resolve(0, &Request{
		Kind: KindTime,
		Options: Options{
			Hour12:    boolPtr(true),
			HourCycle: strPtr("invalid"),
		},
	}, true)
	if err != nil || resolved == nil || resolved.HourCycle != 0 {
		t.Fatalf("hour12 should suppress hourCycle validation: got (%+v, %v)", resolved, err)
	}

	// Style conflicts raise TypeError.
	_, err = Resolve(0, &Request{
		Kind:    KindDateTime,
		Options: Options{DateStyle: strPtr("short"), Year: strPtr("numeric")},
	}, true)
	if !errors.As(err, &de) || de.Kind != ErrType {
		t.Fatalf("mixing dateStyle and year should raise TypeError, got %v", err)
	}
	_, err = Resolve(0, &Request{
		Kind:    KindTime,
		Options: Options{DateStyle: strPtr("short")},
	}, true)
	if !errors.As(err, &de) || de.Kind != ErrType {
		t.Fatalf("dateStyle with KindTime should raise TypeError, got %v", err)
	}
	_, err = Resolve(0, &Request{
		Kind:    KindDate,
		Options: Options{TimeStyle: strPtr("short")},
	}, true)
	if !errors.As(err, &de) || de.Kind != ErrType {
		t.Fatalf("timeStyle with KindDate should raise TypeError, got %v", err)
	}

	// fractionalSecondDigits floors and bounds to [1, 3].
	resolved, err = Resolve(0, &Request{
		Kind:    KindTime,
		Options: Options{FractionalSecondDigits: floatPtr(2.9)},
	}, true)
	if err != nil || resolved.FractionalSecondDigits != 2 {
		t.Fatalf("fractionalSecondDigits(2.9) = (%+v, %v), want 2", resolved, err)
	}
	_, err = Resolve(0, &Request{
		Kind:    KindTime,
		Options: Options{FractionalSecondDigits: floatPtr(4.0)},
	}, true)
	if !errors.As(err, &de) || de.Kind != ErrRange {
		t.Fatalf("fractionalSecondDigits(4.0) should raise RangeError, got %v", err)
	}
}

func TestResolveDefaultsAndEra(t *testing.T) {
	// era alone does not suppress date defaults.
	resolved, err := Resolve(0, &Request{
		Kind:    KindDate,
		Options: Options{Era: strPtr("short")},
	}, true)
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if resolved.Year != DigitsNumeric || resolved.Month != MonthNumeric || resolved.Day != DigitsNumeric {
		t.Errorf("era alone should keep default Y/M/D: %+v", resolved)
	}

	// Explicit weekday suppresses date defaults.
	resolved, err = Resolve(0, &Request{
		Kind:    KindDate,
		Options: Options{Weekday: strPtr("long")},
	}, true)
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if resolved.Year != 0 || resolved.Month != 0 || resolved.Day != 0 || resolved.Weekday != WidthLong {
		t.Errorf("explicit weekday should suppress defaults: %+v", resolved)
	}
}

func TestFormatAndClock(t *testing.T) {
	// 2024-07-15T14:05:09.123Z
	ts := float64(time.Date(2024, 7, 15, 14, 5, 9, 123_000_000, time.UTC).UnixMilli())

	// Standalone 2-digit year fast path.
	opts, err := Resolve(ts, &Request{
		Kind:    KindDate,
		Options: Options{Year: strPtr("2-digit"), TimeZone: strPtr("UTC")},
	}, true)
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	got, err := Format(ts, nil, opts)
	if err != nil || got != "24" {
		t.Fatalf("two-digit year alone = (%q, %v), want 24", got, err)
	}

	// Format with fractionalSecondDigits and 24-hour clock in UTC.
	opts, err = Resolve(ts, &Request{
		Kind: KindTime,
		Options: Options{
			Hour:                   strPtr("2-digit"),
			Minute:                 strPtr("2-digit"),
			Second:                 strPtr("2-digit"),
			FractionalSecondDigits: floatPtr(3),
			HourCycle:              strPtr("h23"),
			TimeZone:               strPtr("UTC"),
		},
	}, true)
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	got, err = Format(ts, nil, opts)
	if err != nil || got != "14:05:09.123" {
		t.Fatalf("formatted time = (%q, %v), want 14:05:09.123", got, err)
	}

	// FormatWithClock uses clock offset when TimeZone is omitted.
	opts, err = Resolve(ts, &Request{
		Kind: KindTime,
		Options: Options{
			Hour:         strPtr("2-digit"),
			Minute:       strPtr("2-digit"),
			Hour12:       boolPtr(false),
			TimeZoneName: strPtr("shortOffset"),
		},
	}, true)
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	got, err = FormatWithClock(ts, nil, opts, fixedClock{offsetMs: 2 * 3600 * 1000})
	if err != nil || got != "16:05 GMT+2" {
		t.Fatalf("FormatWithClock = (%q, %v), want 16:05 GMT+2", got, err)
	}

	// Style preset formatting (full date + short time).
	opts, err = Resolve(ts, &Request{
		Kind: KindDateTime,
		Options: Options{
			DateStyle: strPtr("full"),
			TimeStyle: strPtr("short"),
			TimeZone:  strPtr("UTC"),
		},
	}, true)
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	got, err = Format(ts, nil, opts)
	if err != nil || !strings.Contains(got, "Monday, July 15, 2024") || !strings.Contains(got, "2:05 PM") {
		t.Fatalf("styled format = (%q, %v)", got, err)
	}

	// CalendarAlgorithm aliases and SelectDateFields coverage.
	if cal, ok := CalendarAlgorithm("gregorian"); !ok || cal != "gregory" {
		t.Errorf("CalendarAlgorithm(gregorian) = (%q, %v), want (gregory, true)", cal, ok)
	}
	if _, ok := CalendarAlgorithm("nonexistent"); ok {
		t.Errorf("CalendarAlgorithm(nonexistent) should return false")
	}
	if df := SelectDateFields(true, false, false, false, false); df != DateFieldsY {
		t.Errorf("SelectDateFields(era=true) = %v, want DateFieldsY", df)
	}
	if !DateFieldsYM.IsCalendarPeriod() || DateFieldsYMD.IsCalendarPeriod() {
		t.Errorf("IsCalendarPeriod mismatch")
	}
}

// testInstant is 2024-07-15T14:05:09.123Z, a Monday.
var testInstant = float64(time.Date(2024, 7, 15, 14, 5, 9, 123_000_000, time.UTC).UnixMilli())

func mustFormat(t *testing.T, ts float64, o *DateOptions) string {
	t.Helper()
	got, err := Format(ts, nil, o)
	if err != nil {
		t.Fatalf("Format(%+v) error: %v", o, err)
	}
	return got
}

func wantRange(t *testing.T, err error, contains string) {
	t.Helper()
	var de *DateError
	if !errors.As(err, &de) || de.Kind != ErrRange {
		t.Fatalf("err = %v, want RangeError", err)
	}
	if !strings.Contains(de.Message, contains) {
		t.Fatalf("err message %q does not contain %q", de.Message, contains)
	}
}

func TestDateErrorString(t *testing.T) {
	if got := (&DateError{Kind: ErrRange, Message: "bad"}).Error(); got != "RangeError: bad" {
		t.Errorf("ErrRange Error() = %q", got)
	}
	if got := (&DateError{Kind: ErrType, Message: "bad"}).Error(); got != "TypeError: bad" {
		t.Errorf("ErrType Error() = %q", got)
	}
}

func TestBCP47Validation(t *testing.T) {
	valid := []string{
		"en", "eng", "EN-us", "zh-Hant", "zh-Hant-TW", "es-419",
		"de-DE-1996", "sl-rozaj-biske", "en-1234", "en-US-u-ca-gregory", "en-U-CA-GREGORY",
		"en-u-ca-gregory-t-ja", "en-a-bbb-x-a-ccc", "en-x-private", "en-x-a-b1",
		"en-US-u-nu-latn-x-abcdefgh", "de-1996-1996X",
		// Unicode extension: attributes, then keys (alnum+alpha) with 3-8 values.
		"en-u-attr", "en-u-attr-ca-gregory", "en-u-1a", "en-u-ca-nu-latn",
		// Transform extension: optional source language, then fields (alpha+digit) with values.
		"en-t-ja", "en-t-ja-Latn-JP-fonipa", "en-t-h0-hybrid", "en-t-ja-h0-hybrid-m0-true",
		"en-t-ja-u-ca-gregory", "en-t-ja-419-x-ab",
		// Other extensions take 2-8 byte subtags; non-alphanumeric ones are skipped
		// as ICU4X does, provided at least one alphanumeric subtag is present.
		"en-a-bc", "en-a-abc-a!b", "en-a-bbb-b-ccc",
	}
	for _, tag := range valid {
		if !isValidBCP47(tag) {
			t.Errorf("isValidBCP47(%q) = false, want true", tag)
		}
	}
	invalid := []string{
		"", "-en", "en-", "e", "e1", "abcd", "abcdefghi", "en--US", "en-US-$",
		"de-1996-1996", "sl-rozaj-ROZAJ",
		"en-u", "en-u-a", "en-u-abcdefghi", "en-u-ca-u-nu", "en-U-ca-u-nu",
		"en-u-ca-gregory-U-hc-h12", "en-x", "en-x-abcdefghi", "en-x-a!", "en-$-ab",
		"en-US-u-ca-gregory-x",
		// ICU4X only accepts 2-3 letter language subtags.
		"abcde", "abcdefgh",
		// Unicode keys must be alphanumeric then alphabetic.
		"en-u-a1", "en-u-12", "en-u-ca-gregory-a1", "en-u-ca-gr!go",
		// Transform fields need a value, and the extension needs a language or a field.
		"en-t", "en-t-h0", "en-t-h0-ab", "en-t-12", "en-t-ja-fonipa-fonipa", "en-t-t-ja",
		// Other extensions need an alphanumeric subtag, and singletons may not repeat.
		"en-a", "en-a-a!b", "en-a-bc-a-de", "en-a-abcdefghi",
	}
	for _, tag := range invalid {
		if isValidBCP47(tag) {
			t.Errorf("isValidBCP47(%q) = true, want false", tag)
		}
	}

	// LocaleOf surfaces invalid tags as RangeErrors naming the tag.
	_, err := LocaleOf([]string{"en", "en-x"})
	wantRange(t, err, "invalid language tag: en-x")

	// Helper edge cases.
	if isASCIIAlpha("") || isASCIIDigit("") || isASCIIAlnum("") {
		t.Errorf("empty strings must not classify as alpha/digit/alnum")
	}
	if toLowerASCII('Q') != 'q' || toLowerASCII('1') != '1' {
		t.Errorf("toLowerASCII mismatch")
	}
	if validatePrivateUse([]string{""}) {
		t.Errorf("empty private-use subtag must be invalid")
	}
}

func TestHourCycleResolution(t *testing.T) {
	cases := []struct {
		hc   string
		want HourCycle
	}{
		{"h11", HourCycleH11}, {"h12", HourCycleH12}, {"h23", HourCycleH23}, {"h24", HourCycleH24},
	}
	for _, tc := range cases {
		r, err := Resolve(0, &Request{Kind: KindTime, Options: Options{HourCycle: strPtr(tc.hc)}}, true)
		if err != nil || r.HourCycle != tc.want {
			t.Errorf("hourCycle %s = (%+v, %v), want %d", tc.hc, r, err, tc.want)
		}
	}
	_, err := Resolve(0, &Request{Kind: KindTime, Options: Options{HourCycle: strPtr("h25")}}, true)
	wantRange(t, err, "hourCycle")

	// Invalid hourCycle is rejected even for NaN dates.
	_, err = Resolve(math.NaN(), &Request{Kind: KindTime, Options: Options{HourCycle: strPtr("bogus")}}, true)
	wantRange(t, err, "hourCycle")

	// hour12=false suppresses hourCycle, and the resolved Hour12 is a copy.
	h12 := false
	r, err := Resolve(0, &Request{Kind: KindTime, Options: Options{Hour12: &h12, HourCycle: strPtr("h11")}}, true)
	if err != nil || r.HourCycle != 0 || r.Hour12 == nil || *r.Hour12 || r.Hour12 == &h12 {
		t.Errorf("hour12=false resolution = (%+v, %v)", r, err)
	}
}

func TestOptionParsers(t *testing.T) {
	widths := map[string]Width{"narrow": WidthNarrow, "short": WidthShort, "long": WidthLong}
	for s, want := range widths {
		if got, err := parseWidth(strPtr(s), "weekday"); err != nil || got != want {
			t.Errorf("parseWidth(%s) = (%d, %v)", s, got, err)
		}
	}
	if got, err := parseWidth(nil, "weekday"); err != nil || got != 0 {
		t.Errorf("parseWidth(nil) = (%d, %v)", got, err)
	}
	_, err := parseWidth(strPtr("wide"), "era")
	wantRange(t, err, "era must be")

	digits := map[string]Digits{"2-digit": DigitsTwoDigit, "numeric": DigitsNumeric}
	for s, want := range digits {
		if got, err := parseDigits(strPtr(s), "day"); err != nil || got != want {
			t.Errorf("parseDigits(%s) = (%d, %v)", s, got, err)
		}
	}
	_, err = parseDigits(strPtr("long"), "hour")
	wantRange(t, err, "hour must be")

	months := map[string]Month{"2-digit": MonthTwoDigit, "numeric": MonthNumeric, "narrow": MonthNarrow, "short": MonthShort, "long": MonthLong}
	for s, want := range months {
		if got, err := parseMonth(strPtr(s)); err != nil || got != want {
			t.Errorf("parseMonth(%s) = (%d, %v)", s, got, err)
		}
	}
	_, err = parseMonth(strPtr("full"))
	wantRange(t, err, "month must be")

	zones := map[string]TimeZoneName{
		"short": TZShort, "long": TZLong, "shortOffset": TZShortOffset,
		"longOffset": TZLongOffset, "shortGeneric": TZShortGeneric, "longGeneric": TZLongGeneric,
	}
	for s, want := range zones {
		if got, err := parseZoneName(strPtr(s)); err != nil || got != want {
			t.Errorf("parseZoneName(%s) = (%d, %v)", s, got, err)
		}
	}
	_, err = parseZoneName(strPtr("medium"))
	wantRange(t, err, "timeZoneName must be")

	styles := map[string]Style{"full": StyleFull, "long": StyleLong, "medium": StyleMedium, "short": StyleShort}
	for s, want := range styles {
		if got, err := parseStyle(strPtr(s), "dateStyle"); err != nil || got != want {
			t.Errorf("parseStyle(%s) = (%d, %v)", s, got, err)
		}
	}
	_, err = parseStyle(strPtr("tiny"), "timeStyle")
	wantRange(t, err, "timeStyle must be")

	for _, tc := range []struct {
		in   float64
		want uint8
	}{{1, 1}, {2, 2}, {3, 3}, {1.99, 1}, {3.5, 3}} {
		if got, err := parseFractional(floatPtr(tc.in)); err != nil || got != tc.want {
			t.Errorf("parseFractional(%v) = (%d, %v), want %d", tc.in, got, err, tc.want)
		}
	}
	for _, bad := range []float64{0, 0.9, 4, -1, math.NaN(), math.Inf(1)} {
		_, err := parseFractional(floatPtr(bad))
		wantRange(t, err, "fractionalSecondDigits")
	}
}

func TestResolveFieldErrorsAndDefaults(t *testing.T) {
	// Each invalid component option surfaces as a RangeError naming the option.
	bad := strPtr("bogus")
	cases := []struct {
		name string
		opts Options
	}{
		{"weekday", Options{Weekday: bad}},
		{"era", Options{Era: bad}},
		{"year", Options{Year: bad}},
		{"month", Options{Month: bad}},
		{"day", Options{Day: bad}},
		{"dayPeriod", Options{DayPeriod: bad}},
		{"hour", Options{Hour: bad}},
		{"minute", Options{Minute: bad}},
		{"second", Options{Second: bad}},
		{"fractionalSecondDigits", Options{FractionalSecondDigits: floatPtr(9)}},
		{"timeZoneName", Options{TimeZoneName: bad}},
		{"dateStyle", Options{DateStyle: bad}},
		{"timeStyle", Options{DateStyle: strPtr("short"), TimeStyle: bad}},
	}
	for _, tc := range cases {
		_, err := Resolve(0, &Request{Kind: KindDateTime, Options: tc.opts}, true)
		wantRange(t, err, tc.name)
	}

	// KindTime ignores date-side fields when deciding defaults.
	r, err := Resolve(0, &Request{Kind: KindTime, Options: Options{Weekday: strPtr("short")}}, true)
	if err != nil || r.Hour != DigitsNumeric || r.Minute != DigitsNumeric || r.Second != DigitsNumeric || r.Year != 0 || r.Weekday != WidthShort {
		t.Errorf("KindTime weekday defaults = (%+v, %v)", r, err)
	}
	// KindDateTime with no fields gets both date and time defaults.
	r, err = Resolve(0, &Request{Kind: KindDateTime}, true)
	if err != nil || r.Year != DigitsNumeric || r.Month != MonthNumeric || r.Day != DigitsNumeric || r.Hour != DigitsNumeric {
		t.Errorf("KindDateTime defaults = (%+v, %v)", r, err)
	}
	// An explicit time field suppresses defaults for KindDateTime.
	r, err = Resolve(0, &Request{Kind: KindDateTime, Options: Options{Minute: strPtr("2-digit")}}, true)
	if err != nil || r.Year != 0 || r.Hour != 0 || r.Minute != DigitsTwoDigit {
		t.Errorf("explicit minute = (%+v, %v)", r, err)
	}
	// Style options resolve and leave components zeroed; Calendar/TimeZone are cloned.
	cal, tz := "gregory", "+05:30"
	r, err = Resolve(0, &Request{Kind: KindDateTime, Options: Options{DateStyle: strPtr("long"), TimeStyle: strPtr("medium"), Calendar: &cal, TimeZone: &tz}}, true)
	if err != nil || r.DateStyle != StyleLong || r.TimeStyle != StyleMedium || r.Year != 0 ||
		r.Calendar == &cal || *r.Calendar != cal || r.TimeZone == &tz || *r.TimeZone != tz {
		t.Errorf("styles = (%+v, %v)", r, err)
	}
	// Infinite timestamps resolve to (nil, nil) after validation.
	if r, err := Resolve(math.Inf(-1), &Request{Kind: KindDate}, true); r != nil || err != nil {
		t.Errorf("Resolve(-Inf) = (%v, %v)", r, err)
	}
}

func TestParseTimeZone(t *testing.T) {
	offsets := []struct {
		in   string
		secs int
	}{
		{"UTC", 0}, {"utc", 0}, {"GMT", 0}, {"Z", 0},
		{"+05:30", 5*3600 + 30*60}, {"-04:00", -4 * 3600}, {"+00:00", 0},
		{"+0200", 2 * 3600}, {"-0330", -(3*3600 + 30*60)}, {"+02", 2 * 3600},
		{"UTC+02:00", 2 * 3600}, {"GMT-07", -7 * 3600}, {"+23:59", 23*3600 + 59*60},
	}
	for _, tc := range offsets {
		loc, err := parseTimeZone(tc.in)
		if err != nil {
			t.Errorf("parseTimeZone(%q) error: %v", tc.in, err)
			continue
		}
		if _, off := time.Unix(0, 0).In(loc).Zone(); off != tc.secs {
			t.Errorf("parseTimeZone(%q) offset = %d, want %d", tc.in, off, tc.secs)
		}
	}
	for _, bad := range []string{"", "+24:00", "+05:60", "+5:30", "+ab", "+0a", "+05-30", "+abcd", "+05:3x", "05:30", "+", "+123456", "Mars/Olympus", "Local"} {
		if _, err := parseTimeZone(bad); err == nil {
			t.Errorf("parseTimeZone(%q) should fail", bad)
		}
	}
	if _, ok := parseFixedOffset("UTC"); ok {
		t.Errorf("parseFixedOffset(UTC) should not match an offset")
	}

	// Resolve validates fixed offsets when zoneData is set.
	if _, err := Resolve(testInstant, &Request{Kind: KindDate, Options: Options{TimeZone: strPtr("-04:00")}}, true); err != nil {
		t.Errorf("Resolve(-04:00) error: %v", err)
	}
	_, err := Resolve(testInstant, &Request{Kind: KindDate, Options: Options{TimeZone: strPtr("+25:00")}}, true)
	wantRange(t, err, "invalid time zone")
}

func TestSelectDateFieldsAllCombinations(t *testing.T) {
	cases := []struct {
		e, y, m, d, w bool
		want          DateFields
	}{
		{false, false, false, false, false, DateFieldsNone},
		{false, true, false, false, false, DateFieldsY},
		{true, false, false, false, false, DateFieldsY},
		{false, false, true, false, false, DateFieldsM},
		{false, true, true, false, false, DateFieldsYM},
		{true, false, true, false, false, DateFieldsYM},
		{false, false, false, true, false, DateFieldsD},
		{false, false, true, true, false, DateFieldsMD},
		{false, true, true, true, false, DateFieldsYMD},
		{false, true, false, true, false, DateFieldsYMD},
		{false, false, false, false, true, DateFieldsE},
		{false, false, false, true, true, DateFieldsDE},
		{false, false, true, true, true, DateFieldsMDE},
		{false, false, true, false, true, DateFieldsMDE},
		{false, true, false, false, true, DateFieldsYMDE},
		{true, true, true, true, true, DateFieldsYMDE},
	}
	for _, tc := range cases {
		if got := SelectDateFields(tc.e, tc.y, tc.m, tc.d, tc.w); got != tc.want {
			t.Errorf("SelectDateFields(%v,%v,%v,%v,%v) = %d, want %d", tc.e, tc.y, tc.m, tc.d, tc.w, got, tc.want)
		}
	}
	period := map[DateFields]bool{DateFieldsY: true, DateFieldsM: true, DateFieldsYM: true}
	for df := DateFieldsNone; df <= DateFieldsYMDE; df++ {
		if got := df.IsCalendarPeriod(); got != period[df] {
			t.Errorf("DateFields(%d).IsCalendarPeriod() = %v", df, got)
		}
	}
}

func TestCalendarAlgorithmNames(t *testing.T) {
	cases := map[string]string{
		"buddhist": "buddhist", "chinese": "chinese", "coptic": "coptic", "dangi": "dangi",
		"ethiopic": "ethiopic", "hebrew": "hebrew", "indian": "indian", "islamic": "islamic",
		"islamic-umalqura": "islamic-umalqura", "islamic-tbla": "islamic-tbla",
		"islamic-rgsa": "islamic-rgsa", "iso8601": "iso8601", "japanese": "japanese",
		"persian": "persian", "roc": "roc",
		"ethioaa": "ethioaa", "ethiopic-amete-alem": "ethioaa",
		"gregory": "gregory", "gregorian": "gregory",
		"islamic-civil": "islamic-civil", "islamicc": "islamic-civil",
	}
	for in, want := range cases {
		if got, ok := CalendarAlgorithm(in); !ok || got != want {
			t.Errorf("CalendarAlgorithm(%q) = (%q, %v), want (%q, true)", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "Gregory", "lunar"} {
		if got, ok := CalendarAlgorithm(bad); ok || got != "" {
			t.Errorf("CalendarAlgorithm(%q) = (%q, %v), want (\"\", false)", bad, got, ok)
		}
	}
}

func TestFormatInvalidAndTwoDigitYear(t *testing.T) {
	for _, ts := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if got, err := Format(ts, nil, &DateOptions{}); err != nil || got != "Invalid Date" {
			t.Errorf("Format(%v) = (%q, %v)", ts, got, err)
		}
	}

	// Invalid explicit time zone surfaces as an error.
	if _, err := Format(0, nil, &DateOptions{TimeZone: strPtr("Mars/Olympus")}); err == nil {
		t.Errorf("Format with invalid zone should fail")
	}

	// 5 BCE (astronomical year -4) distinguishes the 2-digit fast path ("04")
	// from the component path, which converts to the BC year ("05").
	bce := float64(time.Date(-4, 3, 1, 0, 0, 0, 0, time.UTC).UnixMilli())
	utc := strPtr("UTC")
	cases := []struct {
		cal  *string
		kind DateKind
		want string
	}{
		{nil, KindDate, "04"},
		{strPtr("gregorian"), KindDateTime, "04"},
		{strPtr("iso8601"), KindDate, "04"},
		{strPtr("unknown-cal"), KindDate, "04"},
		{strPtr("buddhist"), KindDate, "05"},
		{strPtr("hebrew"), KindDate, "05"},
	}
	for _, tc := range cases {
		o := &DateOptions{Kind: tc.kind, Year: DigitsTwoDigit, Calendar: tc.cal, TimeZone: utc}
		if got := mustFormat(t, bce, o); got != tc.want {
			t.Errorf("two-digit year (cal=%v) = %q, want %q", tc.cal, got, tc.want)
		}
	}

	// The fast path is skipped for KindTime and when any other field is present.
	if got := mustFormat(t, testInstant, &DateOptions{Kind: KindTime, Year: DigitsTwoDigit, TimeZone: utc}); got != "24" {
		t.Errorf("KindTime two-digit year = %q", got)
	}
	if got := mustFormat(t, testInstant, &DateOptions{Year: DigitsTwoDigit, Era: WidthShort, TimeZone: utc}); got != "24 AD" {
		t.Errorf("two-digit year + era = %q", got)
	}

	// Timestamps beyond TimeClip clip to the epoch.
	if got := mustFormat(t, 9e15, &DateOptions{Year: DigitsNumeric, TimeZone: utc}); got != "1970" {
		t.Errorf("clipped year = %q", got)
	}
}

func TestFormatStylePresets(t *testing.T) {
	utc := strPtr("UTC")
	cases := []struct {
		date, tm Style
		want     string
	}{
		{StyleFull, 0, "Monday, July 15, 2024"},
		{StyleLong, 0, "July 15, 2024"},
		{StyleMedium, 0, "Jul 15, 2024"},
		{StyleShort, 0, "7/15/24"},
		{0, StyleFull, "2:05:09 PM UTC"},
		{0, StyleLong, "2:05:09 PM UTC"},
		{0, StyleMedium, "2:05:09 PM"},
		{0, StyleShort, "2:05 PM"},
		{StyleFull, StyleFull, "Monday, July 15, 2024 at 2:05:09 PM UTC"},
		{StyleLong, StyleShort, "July 15, 2024 at 2:05 PM"},
		{StyleMedium, StyleMedium, "Jul 15, 2024, 2:05:09 PM"},
		{StyleShort, StyleShort, "7/15/24, 2:05 PM"},
	}
	for _, tc := range cases {
		o := &DateOptions{DateStyle: tc.date, TimeStyle: tc.tm, TimeZone: utc}
		if got := mustFormat(t, testInstant, o); got != tc.want {
			t.Errorf("styles(%d,%d) = %q, want %q", tc.date, tc.tm, got, tc.want)
		}
	}

	// Long time style uses the zone abbreviation; full uses the zone name.
	o := &DateOptions{TimeStyle: StyleFull, TimeZone: strPtr("+05:30"), HourCycle: HourCycleH23}
	if got := mustFormat(t, testInstant, o); got != "19:35:09 +05:30" {
		t.Errorf("full time +05:30 = %q", got)
	}
	if formatDateStyle(time.Unix(0, 0), 0) != "" {
		t.Errorf("formatDateStyle(0) should be empty")
	}
}

func TestFormatDateComponents(t *testing.T) {
	utc := strPtr("UTC")
	bce := float64(time.Date(-99, 7, 4, 0, 0, 0, 0, time.UTC).UnixMilli()) // 100 BC
	cases := []struct {
		name string
		ts   float64
		o    DateOptions
		want string
	}{
		{"weekday_long", testInstant, DateOptions{Weekday: WidthLong}, "Monday"},
		{"weekday_short", testInstant, DateOptions{Weekday: WidthShort}, "Mon"},
		{"weekday_narrow", testInstant, DateOptions{Weekday: WidthNarrow}, "M"},
		{"month_long", testInstant, DateOptions{Month: MonthLong}, "July"},
		{"month_short", testInstant, DateOptions{Month: MonthShort}, "Jul"},
		{"month_narrow", testInstant, DateOptions{Month: MonthNarrow}, "J"},
		{"month_2digit", testInstant, DateOptions{Month: MonthTwoDigit}, "07"},
		{"month_numeric", testInstant, DateOptions{Month: MonthNumeric}, "7"},
		{"day_2digit", float64(time.Date(2024, 7, 5, 0, 0, 0, 0, time.UTC).UnixMilli()), DateOptions{Day: DigitsTwoDigit}, "05"},
		{"year_numeric", testInstant, DateOptions{Year: DigitsNumeric}, "2024"},
		{"year_month", testInstant, DateOptions{Year: DigitsNumeric, Month: MonthLong}, "July, 2024"},
		{"month_day", testInstant, DateOptions{Month: MonthShort, Day: DigitsNumeric}, "Jul 15"},
		{"ymd_numeric", testInstant, DateOptions{Year: DigitsNumeric, Month: MonthNumeric, Day: DigitsNumeric}, "7/15/2024"},
		{"ymd_2digit", testInstant, DateOptions{Year: DigitsTwoDigit, Month: MonthTwoDigit, Day: DigitsTwoDigit}, "07/15/24"},
		{"ymd_long", testInstant, DateOptions{Year: DigitsNumeric, Month: MonthLong, Day: DigitsNumeric}, "July 15, 2024"},
		{"day_weekday", testInstant, DateOptions{Weekday: WidthShort, Day: DigitsNumeric}, "Mon, 15"},
		{"mde", testInstant, DateOptions{Weekday: WidthLong, Month: MonthLong, Day: DigitsNumeric}, "Monday, July 15"},
		{"ymde", testInstant, DateOptions{Weekday: WidthLong, Year: DigitsNumeric, Month: MonthLong, Day: DigitsNumeric}, "Monday, July 15, 2024"},
		{"era_short_ce", testInstant, DateOptions{Era: WidthShort, Year: DigitsNumeric, Month: MonthNumeric, Day: DigitsNumeric}, "7 15, 2024 AD"},
		{"era_long_ce", testInstant, DateOptions{Era: WidthLong, Year: DigitsNumeric}, "2024 Anno Domini"},
		{"era_narrow_ce", testInstant, DateOptions{Era: WidthNarrow, Year: DigitsNumeric}, "2024 A"},
		{"era_only", testInstant, DateOptions{Era: WidthShort}, "2024 AD"},
		{"era_short_bce", bce, DateOptions{Era: WidthShort, Year: DigitsNumeric}, "100 BC"},
		{"era_long_bce", bce, DateOptions{Era: WidthLong, Year: DigitsNumeric, Month: MonthLong, Day: DigitsNumeric}, "July 4, 100 Before Christ"},
		{"era_narrow_bce", bce, DateOptions{Era: WidthNarrow, Year: DigitsTwoDigit}, "00 B"},
		{"bce_year_numeric", bce, DateOptions{Year: DigitsNumeric}, "100"},
		{"period_widened_by_time", testInstant, DateOptions{Year: DigitsNumeric, Hour: DigitsNumeric}, "7/15/2024, 2 PM"},
		{"period_widened_by_zone", testInstant, DateOptions{Month: MonthLong, TimeZoneName: TZShort}, "July 15, 2024 UTC"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := tc.o
			o.TimeZone = utc
			if got := mustFormat(t, tc.ts, &o); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}

	// Defaults for helper switches.
	inst := time.Date(2024, 7, 15, 0, 0, 0, 0, time.UTC)
	if formatMonthValue(inst, 0) != "7" || formatWeekdayValue(inst, 0) != "Monday" || formatDayValue(inst, 0) != "15" {
		t.Errorf("helper defaults mismatch")
	}
	if defaultMonth(MonthLong) != MonthLong || defaultDigits(DigitsTwoDigit) != DigitsTwoDigit || boolDigits(false) != 0 {
		t.Errorf("default helpers mismatch")
	}
}

func TestFormatTimeComponents(t *testing.T) {
	utc := strPtr("UTC")
	midnight := float64(time.Date(2024, 7, 15, 0, 30, 5, 67_000_000, time.UTC).UnixMilli())
	tru, fls := true, false
	cases := []struct {
		name string
		ts   float64
		o    DateOptions
		want string
	}{
		{"default_12h", testInstant, DateOptions{Hour: DigitsNumeric, Minute: DigitsTwoDigit}, "2:05 PM"},
		{"two_digit_12h", testInstant, DateOptions{Hour: DigitsTwoDigit, Minute: DigitsTwoDigit}, "02:05 PM"},
		{"h11_midnight", midnight, DateOptions{Hour: DigitsNumeric, Minute: DigitsNumeric, HourCycle: HourCycleH11}, "0:30 AM"},
		{"h12_midnight", midnight, DateOptions{Hour: DigitsNumeric, Minute: DigitsNumeric, HourCycle: HourCycleH12}, "12:30 AM"},
		{"h23_midnight", midnight, DateOptions{Hour: DigitsNumeric, Minute: DigitsNumeric, HourCycle: HourCycleH23}, "00:30"},
		{"h24_midnight", midnight, DateOptions{Hour: DigitsNumeric, Minute: DigitsNumeric, HourCycle: HourCycleH24}, "24:30"},
		{"h24_afternoon", testInstant, DateOptions{Hour: DigitsNumeric, HourCycle: HourCycleH24}, "14"},
		{"hour12_true", midnight, DateOptions{Hour: DigitsNumeric, Minute: DigitsNumeric, Hour12: &tru, HourCycle: HourCycleH23}, "12:30 AM"},
		{"hour12_false", midnight, DateOptions{Hour: DigitsNumeric, Minute: DigitsNumeric, Hour12: &fls, HourCycle: HourCycleH11}, "00:30"},
		{"day_period_only", testInstant, DateOptions{DayPeriod: WidthShort}, "2 PM"},
		{"hms", testInstant, DateOptions{Hour: DigitsNumeric, Minute: DigitsNumeric, Second: DigitsNumeric, HourCycle: HourCycleH23}, "14:05:09"},
		{"frac1", midnight, DateOptions{Second: DigitsNumeric, FractionalSecondDigits: 1, HourCycle: HourCycleH23}, "05.0"},
		{"frac2", midnight, DateOptions{Second: DigitsNumeric, FractionalSecondDigits: 2, HourCycle: HourCycleH23}, "05.06"},
		{"frac3_only", midnight, DateOptions{FractionalSecondDigits: 3, HourCycle: HourCycleH23}, "05.067"},
		{"date_time_zone", testInstant, DateOptions{Year: DigitsNumeric, Month: MonthNumeric, Day: DigitsNumeric, Hour: DigitsNumeric, Minute: DigitsTwoDigit, TimeZoneName: TZShortOffset}, "7/15/2024, 2:05 PM GMT"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := tc.o
			o.TimeZone = utc
			if got := mustFormat(t, tc.ts, &o); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFormatTimeZoneNames(t *testing.T) {
	cases := []struct {
		zone string
		kind TimeZoneName
		want string
	}{
		{"+05:30", TZShort, "+05:30"},
		{"+05:30", TZLong, "+05:30"},
		{"+05:30", TZShortOffset, "GMT+5:30"},
		{"+05:30", TZLongOffset, "GMT+05:30"},
		{"+05:30", TZShortGeneric, "+05:30"},
		{"+05:30", TZLongGeneric, "+05:30"},
		{"-04:00", TZShortOffset, "GMT-4"},
		{"-04:00", TZLongOffset, "GMT-04:00"},
		{"-0330", TZShortOffset, "GMT-3:30"},
		{"+00:00", TZShortOffset, "GMT"},
		{"+00:00", TZLongOffset, "GMT"},
		{"UTC", TZShort, "UTC"},
		{"UTC", TZLong, "UTC"},
		{"GMT", TZLongGeneric, "GMT"},
	}
	for _, tc := range cases {
		o := &DateOptions{TimeZoneName: tc.kind, TimeZone: strPtr(tc.zone)}
		if got := mustFormat(t, testInstant, o); got != tc.want {
			t.Errorf("zone %s kind %d = %q, want %q", tc.zone, tc.kind, got, tc.want)
		}
	}

	// Unnamed fixed zones fall back to offsets (short) or the empty abbreviation (long).
	inst := time.Unix(0, 0).In(time.FixedZone("", -(9*3600 + 30*60)))
	if got := formatZone(inst, "", TZShort); got != "GMT-9:30" {
		t.Errorf("unnamed short = %q", got)
	}
	if got := formatZone(inst, "", TZLong); got != "" {
		t.Errorf("unnamed long = %q", got)
	}
	if got := formatOffsetLong(-(9*3600 + 30*60)); got != "GMT-09:30" {
		t.Errorf("formatOffsetLong = %q", got)
	}
}

func TestFormatClocks(t *testing.T) {
	hm := func() *DateOptions {
		return &DateOptions{Hour: DigitsTwoDigit, Minute: DigitsTwoDigit, HourCycle: HourCycleH23, TimeZoneName: TZShort}
	}

	// Run clock offsets: zero maps to UTC, others to GMT±h[:mm] names.
	cases := []struct {
		offsetMs float64
		want     string
	}{
		{0, "14:05 UTC"},
		{5.5 * 3600 * 1000, "19:35 GMT+5:30"},
		{-4 * 3600 * 1000, "10:05 GMT-4"},
	}
	for _, tc := range cases {
		got, err := FormatWithClock(testInstant, []string{"en-GB"}, hm(), fixedClock{offsetMs: tc.offsetMs})
		if err != nil || got != tc.want {
			t.Errorf("clock %v = (%q, %v), want %q", tc.offsetMs, got, err, tc.want)
		}
	}

	// An explicit timeZone overrides the clock.
	o := hm()
	o.TimeZone = strPtr("-04:00")
	if got, err := FormatWithClock(testInstant, nil, o, fixedClock{offsetMs: 3600 * 1000}); err != nil || got != "10:05 -04:00" {
		t.Errorf("timeZone over clock = (%q, %v)", got, err)
	}

	// Host local zone: zero offset is named UTC, otherwise the local abbreviation.
	saved := time.Local
	defer func() { time.Local = saved }()
	time.Local = time.FixedZone("TST", 2*3600)
	if got := mustFormat(t, testInstant, hm()); got != "16:05 TST" {
		t.Errorf("local TST = %q", got)
	}
	time.Local = time.FixedZone("ZZZ", 0)
	if got := mustFormat(t, testInstant, hm()); got != "14:05 UTC" {
		t.Errorf("local zero offset = %q", got)
	}
	// Local path clamps extreme instants without panicking.
	if _, err := Format(-8.64e15, nil, hm()); err != nil {
		t.Errorf("local extreme instant error: %v", err)
	}
}
