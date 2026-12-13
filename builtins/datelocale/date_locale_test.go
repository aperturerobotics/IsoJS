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
	cal, tz := "gregory", "Asia/Kolkata"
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
