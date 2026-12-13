package locale

import (
	"math"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/hostfunc"
)

func TestFallbackLocale(t *testing.T) {
	// Verify FallbackLocale date formatting across DateTime, Date, Time, and invalid dates.
	var fb FallbackLocale
	dt, err := fb.FormatDate(0, nil, DateOptions{Kind: DateKindDateTime})
	if err != nil || dt != "1970-01-01T00:00:00.000Z" {
		t.Fatalf("DateTime(0) = (%q, %v)", dt, err)
	}
	d, err := fb.FormatDate(0, nil, DateOptions{Kind: DateKindDate})
	if err != nil || d != "1970-01-01" {
		t.Fatalf("Date(0) = (%q, %v)", d, err)
	}

	tm, err := fb.FormatDate(0, nil, DateOptions{Kind: DateKindTime})
	if err != nil || tm != "00:00:00.000Z" {
		t.Fatalf("Time(0) = (%q, %v)", tm, err)
	}
	inv, err := fb.FormatDate(math.NaN(), nil, DateOptions{})
	if err != nil || inv != "Invalid Date" {
		t.Fatalf("Date(NaN) = (%q, %v)", inv, err)
	}

	// Verify FallbackLocale number formatting for floats, special values, and BigInts.
	cases := []struct {
		in   Numeric
		want string
	}{
		{NumericNumber(42.5), "42.5"},
		{NumericNumber(math.Copysign(0, -1)), "0"},
		{NumericNumber(math.NaN()), "NaN"},
		{NumericNumber(math.Inf(1)), "Infinity"},
		{NumericNumber(math.Inf(-1)), "-Infinity"},
		{NumericBigInt("-12345678901234567890"), "-12345678901234567890"},
	}
	for _, tc := range cases {
		got, err := fb.FormatNumber(tc.in, nil, NumberOptions{})
		if err != nil || got != tc.want {
			t.Fatalf("FormatNumber(%#v) = (%q, %v), want %q", tc.in, got, err, tc.want)
		}
	}

	// Verify FallbackLocale UTF-16 code-unit comparison.
	cmp, err := fb.Compare(hostfunc.NewHostString("abc"), hostfunc.NewHostString("abd"), nil, nil)
	if err != nil || cmp != -1 {
		t.Fatalf("Compare(abc, abd) = (%d, %v)", cmp, err)
	}
	cmp, err = fb.Compare(hostfunc.NewHostString("abc"), hostfunc.NewHostString("abc"), nil, nil)
	if err != nil || cmp != 0 {
		t.Fatalf("Compare(abc, abc) = (%d, %v)", cmp, err)
	}
}

func TestIcuLocaleDateAndNumber(t *testing.T) {
	// Verify IcuLocale date formatting with UTC, custom timeZone, hour12, and invalid zone.
	var icu IcuLocale
	utc := "UTC"
	h12 := true
	got, err := icu.FormatDate(0, []string{"en-US"}, DateOptions{
		Kind:     DateKindTime,
		TimeZone: &utc,
		Hour12:   &h12,
	})
	if err != nil || got != "12:00:00 AM" {
		t.Fatalf("FormatDate 12h UTC = (%q, %v)", got, err)
	}
	badZone := "Not/A_Real_Zone"
	if _, err := icu.FormatDate(0, nil, DateOptions{TimeZone: &badZone}); err == nil {
		t.Fatal("expected error for invalid time zone")
	}

	// Verify IcuLocale number formatting with grouping, sign display, and fraction digits.
	num, err := icu.FormatNumber(NumericNumber(12345.678), []string{"en-US"}, NumberOptions{
		MinimumIntegerDigits:  1,
		MinimumFractionDigits: 1,
		MaximumFractionDigits: 2,
		RoundingMode:          RoundingModeHalfExpand,
		UseGrouping:           GroupingAuto,
		SignDisplay:           SignDisplayAlways,
	})
	if err != nil || num != "+12,345.68" {
		t.Fatalf("FormatNumber = (%q, %v), want +12,345.68", num, err)
	}
	stripped, err := icu.FormatNumber(NumericNumber(42.0), nil, NumberOptions{
		MinimumIntegerDigits:  1,
		MinimumFractionDigits: 2,
		MaximumFractionDigits: 2,
		StripIfInteger:        true,
		UseGrouping:           GroupingNever,
		SignDisplay:           SignDisplayAuto,
	})
	if err != nil || stripped != "42" {
		t.Fatalf("StripIfInteger = (%q, %v), want 42", stripped, err)
	}
	bi, err := icu.FormatNumber(NumericBigInt("1000000"), nil, NumberOptions{
		UseGrouping: GroupingAlways,
		SignDisplay: SignDisplayAuto,
	})
	if err != nil || bi != "1,000,000" {
		t.Fatalf("BigInt FormatNumber = (%q, %v)", bi, err)
	}
}

func TestIcuLocaleCompareAndResolve(t *testing.T) {
	// Verify base sensitivity, ignorePunctuation, caseFirst, and numeric collation.
	var icu IcuLocale
	base := SensitivityBase
	cmp, err := icu.Compare(hostfunc.NewHostString("Apple"), hostfunc.NewHostString("apple"), nil, &CollatorOptions{
		Sensitivity: &base,
	})
	if err != nil || cmp != 0 {
		t.Fatalf("Base sensitivity Compare = (%d, %v)", cmp, err)
	}
	upper := CaseFirstUpper
	cmp, err = icu.Compare(hostfunc.NewHostString("A"), hostfunc.NewHostString("a"), nil, &CollatorOptions{
		CaseFirst: &upper,
	})
	if err != nil || cmp != -1 {
		t.Fatalf("CaseFirstUpper Compare(A, a) = (%d, %v)", cmp, err)
	}

	numeric := true
	cmp, err = icu.Compare(hostfunc.NewHostString("item2"), hostfunc.NewHostString("item10"), nil, &CollatorOptions{
		Numeric: &numeric,
	})
	if err != nil || cmp != -1 {
		t.Fatalf("Numeric Compare(item2, item10) = (%d, %v)", cmp, err)
	}
	cmp, err = icu.Compare(hostfunc.NewHostString("a-b"), hostfunc.NewHostString("ab"), nil, &CollatorOptions{
		IgnorePunctuation: true,
		Sensitivity:       &base,
	})
	if err != nil || cmp != 0 {
		t.Fatalf("IgnorePunctuation Compare = (%d, %v)", cmp, err)
	}

	// Verify ResolveLocaleProvider returns host provider when set and IcuLocale otherwise.
	if _, ok := ResolveLocaleProvider(nil).(IcuLocale); !ok {
		t.Fatal("expected default IcuLocale")
	}
	if _, ok := ResolveLocaleProvider(FallbackLocale{}).(FallbackLocale); !ok {
		t.Fatal("expected custom FallbackLocale")
	}
}

func ptr[T any](v T) *T { return &v }

func hs(s string) HostString { return hostfunc.NewHostString(s) }

func TestIcuFormatDateValidity(t *testing.T) {
	var icu IcuLocale
	// Non-finite or out-of-range time values are "Invalid Date" without error.
	for _, ms := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), 8.64e15 + 1, -8.64e15 - 1} {
		for _, kind := range []DateKind{DateKindDateTime, DateKindDate, DateKindTime} {
			got, err := icu.FormatDate(ms, nil, DateOptions{Kind: kind})
			if err != nil || got != "Invalid Date" {
				t.Errorf("FormatDate(%v, kind %d) = (%q, %v)", ms, kind, got, err)
			}
		}
	}
	// Invalid time zones error even when the timestamp is valid; invalid timestamps win.
	got, err := icu.FormatDate(0, nil, DateOptions{TimeZone: ptr("Mars/Olympus")})
	if err == nil || got != "" || !strings.Contains(err.Error(), "Mars/Olympus") {
		t.Fatalf("invalid zone = (%q, %v)", got, err)
	}
	if got, err := icu.FormatDate(math.NaN(), nil, DateOptions{TimeZone: ptr("Mars/Olympus")}); err != nil || got != "Invalid Date" {
		t.Fatalf("NaN with invalid zone = (%q, %v)", got, err)
	}
}

func TestIcuFormatDateZonesAndKinds(t *testing.T) {
	var icu IcuLocale
	const hms = 3723004 // 01:02:03.004 UTC on 1970-01-01
	cases := []struct {
		name string
		ms   float64
		opts DateOptions
		want string
	}{
		{"default datetime", hms, DateOptions{}, "1970-01-01 01:02:03"},
		{"date", hms, DateOptions{Kind: DateKindDate}, "1970-01-01"},
		{"time", hms, DateOptions{Kind: DateKindTime}, "01:02:03"},
		{"empty zone is UTC", 0, DateOptions{TimeZone: ptr("")}, "1970-01-01 00:00:00"},
		{"explicit UTC", 0, DateOptions{TimeZone: ptr("UTC")}, "1970-01-01 00:00:00"},
		{"new york", 0, DateOptions{TimeZone: ptr("America/New_York")}, "1969-12-31 19:00:00"},
		{"new york date", 0, DateOptions{Kind: DateKindDate, TimeZone: ptr("America/New_York")}, "1969-12-31"},
		{"kolkata", 0, DateOptions{TimeZone: ptr("Asia/Kolkata")}, "1970-01-01 05:30:00"},
		{"negative 1ms", -1, DateOptions{}, "1969-12-31 23:59:59"},
		{"negative 1.5s", -1500, DateOptions{}, "1969-12-31 23:59:58"},
		{"negative whole second", -1000, DateOptions{}, "1969-12-31 23:59:59"},
		{"fractional ms truncates", 999.9, DateOptions{Kind: DateKindTime}, "00:00:00"},
		{"leap day", 951782400000, DateOptions{Kind: DateKindDate}, "2000-02-29"},
		{"max time", 8.64e15, DateOptions{Kind: DateKindTime}, "00:00:00"},
	}
	for _, tc := range cases {
		got, err := icu.FormatDate(tc.ms, []string{"en-US"}, tc.opts)
		if err != nil || got != tc.want {
			t.Errorf("%s: FormatDate = (%q, %v), want %q", tc.name, got, err, tc.want)
		}
	}
}

func TestIcuFormatDateHourCycles(t *testing.T) {
	var icu IcuLocale
	const hour = 3_600_000
	hours := []float64{0, 1 * hour, 11*hour + 59*60_000, 12 * hour, 13 * hour, 23 * hour}
	cases := []struct {
		name string
		opts DateOptions
		want []string
	}{
		{"default h23", DateOptions{}, []string{"00:00:00", "01:00:00", "11:59:00", "12:00:00", "13:00:00", "23:00:00"}},
		{"h11", DateOptions{HourCycle: ptr(HourCycleH11)}, []string{"00:00:00 AM", "01:00:00 AM", "11:59:00 AM", "00:00:00 PM", "01:00:00 PM", "11:00:00 PM"}},
		{"h12", DateOptions{HourCycle: ptr(HourCycleH12)}, []string{"12:00:00 AM", "01:00:00 AM", "11:59:00 AM", "12:00:00 PM", "01:00:00 PM", "11:00:00 PM"}},
		{"h23", DateOptions{HourCycle: ptr(HourCycleH23)}, []string{"00:00:00", "01:00:00", "11:59:00", "12:00:00", "13:00:00", "23:00:00"}},
		{"h24", DateOptions{HourCycle: ptr(HourCycleH24)}, []string{"24:00:00", "01:00:00", "11:59:00", "12:00:00", "13:00:00", "23:00:00"}},
		{"hour12 true", DateOptions{Hour12: ptr(true)}, []string{"12:00:00 AM", "01:00:00 AM", "11:59:00 AM", "12:00:00 PM", "01:00:00 PM", "11:00:00 PM"}},
		{"hour12 false", DateOptions{Hour12: ptr(false)}, []string{"00:00:00", "01:00:00", "11:59:00", "12:00:00", "13:00:00", "23:00:00"}},
		{"hour12 false overrides h11", DateOptions{Hour12: ptr(false), HourCycle: ptr(HourCycleH11)}, []string{"00:00:00", "01:00:00", "11:59:00", "12:00:00", "13:00:00", "23:00:00"}},
		{"hour12 true overrides h24", DateOptions{Hour12: ptr(true), HourCycle: ptr(HourCycleH24)}, []string{"12:00:00 AM", "01:00:00 AM", "11:59:00 AM", "12:00:00 PM", "01:00:00 PM", "11:00:00 PM"}},
	}
	for _, tc := range cases {
		for i, ms := range hours {
			opts := tc.opts
			opts.Kind = DateKindTime
			got, err := icu.FormatDate(ms, nil, opts)
			if err != nil || got != tc.want[i] {
				t.Errorf("%s at %v: FormatDate = (%q, %v), want %q", tc.name, ms, got, err, tc.want[i])
			}
		}
	}
	// DateTime combines the date with the cycle-specific time.
	got, _ := icu.FormatDate(0, nil, DateOptions{HourCycle: ptr(HourCycleH24)})
	if got != "1970-01-01 24:00:00" {
		t.Fatalf("h24 datetime = %q", got)
	}
}

func TestIcuFormatNumberSpecialValues(t *testing.T) {
	var icu IcuLocale
	for _, sd := range []SignDisplay{SignDisplayAuto, SignDisplayNever, SignDisplayAlways, SignDisplayExceptZero, SignDisplayNegative} {
		opts := NumberOptions{SignDisplay: sd, MinimumIntegerDigits: 5, MinimumFractionDigits: 2}
		for in, want := range map[float64]string{math.Inf(1): "∞", math.Inf(-1): "-∞"} {
			if got, err := icu.FormatNumber(NumericNumber(in), nil, opts); err != nil || got != want {
				t.Errorf("sign %d FormatNumber(%v) = (%q, %v), want %q", sd, in, got, err, want)
			}
		}
		if got, _ := icu.FormatNumber(NumericNumber(math.NaN()), nil, opts); got != "NaN" {
			t.Errorf("sign %d FormatNumber(NaN) = %q", sd, got)
		}
	}
}

func TestIcuFormatNumberBigInt(t *testing.T) {
	var icu IcuLocale
	cases := []struct {
		in   string
		opts NumberOptions
		want string
	}{
		{"0", NumberOptions{}, "0"},
		{"5", NumberOptions{}, "5"},
		{"-5", NumberOptions{}, "-5"},
		{"123", NumberOptions{}, "123"},
		{"1234", NumberOptions{}, "1,234"},
		{"-1234567", NumberOptions{}, "-1,234,567"},
		{"12345678901234567890", NumberOptions{}, "12,345,678,901,234,567,890"},
		{"1234", NumberOptions{UseGrouping: GroupingNever}, "1234"},
		{"1234", NumberOptions{UseGrouping: GroupingMin2}, "1234"},
		{"12345", NumberOptions{UseGrouping: GroupingMin2}, "12,345"},
		{"0", NumberOptions{SignDisplay: SignDisplayAlways}, "+0"},
		{"0", NumberOptions{SignDisplay: SignDisplayExceptZero}, "0"},
		{"5", NumberOptions{SignDisplay: SignDisplayExceptZero}, "+5"},
		{"-5", NumberOptions{SignDisplay: SignDisplayNever}, "5"},
		{"-5", NumberOptions{SignDisplay: SignDisplayNegative}, "-5"},
		{"7", NumberOptions{MinimumIntegerDigits: 3}, "007"},
		{"-7", NumberOptions{MinimumIntegerDigits: 5}, "-00,007"},
		{"7", NumberOptions{MinimumFractionDigits: 2, MaximumFractionDigits: 3}, "7.00"},
		{"7", NumberOptions{MinimumFractionDigits: 2, StripIfInteger: true}, "7"},
	}
	for _, tc := range cases {
		got, err := icu.FormatNumber(NumericBigInt(tc.in), nil, tc.opts)
		if err != nil || got != tc.want {
			t.Errorf("BigInt %s %+v = (%q, %v), want %q", tc.in, tc.opts, got, err, tc.want)
		}
	}
}

func TestIcuFormatNumberRoundingModes(t *testing.T) {
	var icu IcuLocale
	inputs := []float64{1.4, 1.5, 1.6, 2.5, -1.4, -1.5, -2.5, -1.6}
	cases := []struct {
		mode RoundingMode
		want []string
	}{
		{RoundingModeCeil, []string{"2", "2", "2", "3", "-1", "-1", "-2", "-1"}},
		{RoundingModeFloor, []string{"1", "1", "1", "2", "-2", "-2", "-3", "-2"}},
		{RoundingModeExpand, []string{"2", "2", "2", "3", "-2", "-2", "-3", "-2"}},
		{RoundingModeTrunc, []string{"1", "1", "1", "2", "-1", "-1", "-2", "-1"}},
		{RoundingModeHalfCeil, []string{"1", "2", "2", "3", "-1", "-1", "-2", "-2"}},
		{RoundingModeHalfFloor, []string{"1", "1", "2", "2", "-1", "-2", "-3", "-2"}},
		{RoundingModeHalfExpand, []string{"1", "2", "2", "3", "-1", "-2", "-3", "-2"}},
		{RoundingModeHalfTrunc, []string{"1", "1", "2", "2", "-1", "-1", "-2", "-2"}},
		{RoundingModeHalfEven, []string{"1", "2", "2", "2", "-1", "-2", "-2", "-2"}},
	}
	for _, tc := range cases {
		for i, in := range inputs {
			got, err := icu.FormatNumber(NumericNumber(in), nil, NumberOptions{RoundingMode: tc.mode})
			if err != nil || got != tc.want[i] {
				t.Errorf("mode %d FormatNumber(%v) = (%q, %v), want %q", tc.mode, in, got, err, tc.want[i])
			}
		}
	}

	// Rounding works on the shortest decimal form, so binary noise has no effect.
	precise := []struct {
		in      float64
		maxFrac uint8
		mode    RoundingMode
		want    string
	}{
		{1.005, 2, RoundingModeHalfExpand, "1.01"},
		{1.1, 1, RoundingModeCeil, "1.1"},
		{1.1, 2, RoundingModeCeil, "1.1"},
		{0.3, 1, RoundingModeFloor, "0.3"},
		{0.125, 2, RoundingModeHalfEven, "0.12"},
		{0.375, 2, RoundingModeHalfEven, "0.38"},
		{0.135, 2, RoundingModeHalfEven, "0.14"},
		{1.25000001, 1, RoundingModeHalfTrunc, "1.3"},
		{1.25000001, 1, RoundingModeHalfEven, "1.3"},
		{0.999, 2, RoundingModeHalfExpand, "1"},
		{9.995, 2, RoundingModeHalfExpand, "10"},
		{99.5, 0, RoundingModeHalfExpand, "100"},
		{0.5, 0, RoundingModeHalfExpand, "1"},
		{0.4, 0, RoundingModeExpand, "1"},
		{5e-324, 3, RoundingModeExpand, "0.001"},
		{5e-324, 3, RoundingModeHalfExpand, "0"},
		{1e21, 0, RoundingModeHalfExpand, "1,000,000,000,000,000,000,000"},
		{123.456, 20, RoundingModeHalfExpand, "123.456"},
	}
	for _, tc := range precise {
		got, err := icu.FormatNumber(NumericNumber(tc.in), nil, NumberOptions{MaximumFractionDigits: tc.maxFrac, RoundingMode: tc.mode})
		if err != nil || got != tc.want {
			t.Errorf("FormatNumber(%v, maxFrac %d, mode %d) = (%q, %v), want %q", tc.in, tc.maxFrac, tc.mode, got, err, tc.want)
		}
	}
}

func TestRoundDecimal(t *testing.T) {
	cases := []struct {
		exact    string
		decimals int
		mode     RoundingMode
		neg      bool
		intPart  string
		fracPart string
	}{
		{"12", 2, RoundingModeExpand, false, "12", ""},
		{"1.5", 3, RoundingModeExpand, false, "1", "5"},
		{"1.200", 1, RoundingModeCeil, false, "1", "2"},
		{"1.25", 1, RoundingModeHalfEven, false, "1", "2"},
		{"1.35", 1, RoundingModeHalfEven, false, "1", "4"},
		{"2.5", 0, RoundingModeHalfEven, false, "2", ""},
		{"3.5", 0, RoundingModeHalfEven, false, "4", ""},
		{"9.96", 1, RoundingModeHalfExpand, false, "10", "0"},
		{"0.96", 1, RoundingModeHalfExpand, false, "1", "0"},
		{"99.99", 0, RoundingModeCeil, false, "100", ""},
		{"0.01", 1, RoundingModeCeil, true, "0", "0"},
		{"0.01", 1, RoundingModeFloor, true, "0", "1"},
		{"0.05", 1, RoundingModeHalfCeil, true, "0", "0"},
		{"0.05", 1, RoundingModeHalfFloor, true, "0", "1"},
		{"0.0501", 1, RoundingModeHalfTrunc, false, "0", "1"},
		{"0.0499", 1, RoundingModeHalfExpand, false, "0", "0"},
	}
	for _, tc := range cases {
		i, f := roundDecimal(tc.exact, tc.decimals, tc.mode, tc.neg)
		if i != tc.intPart || f != tc.fracPart {
			t.Errorf("roundDecimal(%q, %d, %d, %v) = (%q, %q), want (%q, %q)", tc.exact, tc.decimals, tc.mode, tc.neg, i, f, tc.intPart, tc.fracPart)
		}
	}
}

func TestIcuFormatNumberDigitsAndStrip(t *testing.T) {
	var icu IcuLocale
	cases := []struct {
		name string
		in   float64
		opts NumberOptions
		want string
	}{
		{"zero options integer", 42, NumberOptions{}, "42"},
		{"zero options truncates by ceil default", 0.2, NumberOptions{}, "1"},
		{"maxFrac < minFrac uses minFrac", 1.23456, NumberOptions{MinimumFractionDigits: 3, MaximumFractionDigits: 1, RoundingMode: RoundingModeHalfExpand}, "1.235"},
		{"pads to minFrac", 1.5, NumberOptions{MinimumFractionDigits: 3, MaximumFractionDigits: 3}, "1.500"},
		{"trims to minFrac", 1.5, NumberOptions{MinimumFractionDigits: 0, MaximumFractionDigits: 3}, "1.5"},
		{"integer gets minFrac", 42, NumberOptions{MinimumFractionDigits: 2, MaximumFractionDigits: 2}, "42.00"},
		{"strip integer", 42, NumberOptions{MinimumFractionDigits: 2, MaximumFractionDigits: 2, StripIfInteger: true}, "42"},
		{"strip keeps fraction", 1.5, NumberOptions{MinimumFractionDigits: 2, MaximumFractionDigits: 2, StripIfInteger: true}, "1.50"},
		{"strip after rounding to integer", 1.999, NumberOptions{MinimumFractionDigits: 2, MaximumFractionDigits: 2, StripIfInteger: true, RoundingMode: RoundingModeHalfExpand}, "2"},
		{"no strip after rounding", 1.999, NumberOptions{MinimumFractionDigits: 2, MaximumFractionDigits: 2, RoundingMode: RoundingModeHalfExpand}, "2.00"},
		{"min integer digits", 42, NumberOptions{MinimumIntegerDigits: 3, UseGrouping: GroupingNever}, "042"},
		{"min integer digits grouped", 42, NumberOptions{MinimumIntegerDigits: 5}, "00,042"},
		{"min integer digits fraction", 0.5, NumberOptions{MinimumIntegerDigits: 2, MaximumFractionDigits: 1}, "00.5"},
		{"min integer digits shorter", 12345, NumberOptions{MinimumIntegerDigits: 2, UseGrouping: GroupingNever}, "12345"},
		{"min integer zero keeps zero", 0.5, NumberOptions{MaximumFractionDigits: 1}, "0.5"},
		{"exact float digits", 0.1, NumberOptions{MaximumFractionDigits: 20}, "0.1"},
	}
	for _, tc := range cases {
		got, err := icu.FormatNumber(NumericNumber(tc.in), nil, tc.opts)
		if err != nil || got != tc.want {
			t.Errorf("%s: FormatNumber(%v) = (%q, %v), want %q", tc.name, tc.in, got, err, tc.want)
		}
	}
}

func TestIcuFormatNumberGrouping(t *testing.T) {
	var icu IcuLocale
	inputs := []float64{999, 1000, 10000, 100000, 1000000, -1234.5}
	cases := []struct {
		grouping Grouping
		want     []string
	}{
		{GroupingAuto, []string{"999", "1,000", "10,000", "100,000", "1,000,000", "-1,234.5"}},
		{GroupingAlways, []string{"999", "1,000", "10,000", "100,000", "1,000,000", "-1,234.5"}},
		{GroupingMin2, []string{"999", "1000", "10,000", "100,000", "1,000,000", "-1234.5"}},
		{GroupingNever, []string{"999", "1000", "10000", "100000", "1000000", "-1234.5"}},
		{Grouping(99), []string{"999", "1000", "10000", "100000", "1000000", "-1234.5"}},
	}
	for _, tc := range cases {
		for i, in := range inputs {
			opts := NumberOptions{UseGrouping: tc.grouping, MaximumFractionDigits: 3, RoundingMode: RoundingModeHalfExpand}
			got, err := icu.FormatNumber(NumericNumber(in), nil, opts)
			if err != nil || got != tc.want[i] {
				t.Errorf("grouping %d FormatNumber(%v) = (%q, %v), want %q", tc.grouping, in, got, err, tc.want[i])
			}
		}
	}
}

func TestInsertCommas(t *testing.T) {
	cases := map[string]string{
		"1":          "1",
		"12":         "12",
		"123":        "123",
		"1234":       "1,234",
		"12345":      "12,345",
		"123456":     "123,456",
		"1234567":    "1,234,567",
		"123456789":  "123,456,789",
		"1234567890": "1,234,567,890",
	}
	for in, want := range cases {
		if got := insertCommas(in); got != want {
			t.Errorf("insertCommas(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIcuFormatNumberSignDisplay(t *testing.T) {
	var icu IcuLocale
	negZero := math.Copysign(0, -1)
	inputs := []float64{1.5, -1.5, 0, negZero, -0.04}
	cases := []struct {
		sd   SignDisplay
		want []string
	}{
		{SignDisplayAuto, []string{"1.5", "-1.5", "0", "-0", "-0"}},
		{SignDisplayNever, []string{"1.5", "1.5", "0", "0", "0"}},
		{SignDisplayAlways, []string{"+1.5", "-1.5", "+0", "-0", "-0"}},
		{SignDisplayExceptZero, []string{"+1.5", "-1.5", "0", "0", "0"}},
		{SignDisplayNegative, []string{"1.5", "-1.5", "0", "0", "0"}},
		{SignDisplay(99), []string{"1.5", "-1.5", "0", "-0", "-0"}},
	}
	for _, tc := range cases {
		for i, in := range inputs {
			opts := NumberOptions{SignDisplay: tc.sd, MaximumFractionDigits: 1, RoundingMode: RoundingModeHalfExpand}
			got, err := icu.FormatNumber(NumericNumber(in), nil, opts)
			if err != nil || got != tc.want[i] {
				t.Errorf("sign %d FormatNumber(%v) = (%q, %v), want %q", tc.sd, in, got, err, tc.want[i])
			}
		}
	}
}

func TestFallbackCompareUsesUTF16(t *testing.T) {
	// FallbackLocale orders by UTF-16 code units whatever the options.
	ill := hostfunc.HostStringFromUTF16([]uint16{'a', 0xD800})
	cases := []struct {
		a, b HostString
		want int
	}{
		{hs(""), hs(""), 0},
		{hs(""), hs("a"), -1},
		{hs("a"), hs(""), 1},
		{hs("a"), hs("ab"), -1},
		{hs("ab"), hs("a"), 1},
		{hs("B"), hs("a"), -1},
		{hs("a"), hs("B"), 1},
		{hs("abc"), hs("abd"), -1},
		{hs("￿"), hs("😀"), 1},
		{hs("😀"), hs("￿"), -1},
		{ill, hs("a"), 1},
		{ill, hostfunc.HostStringFromUTF16([]uint16{'a', 0xD800}), 0},
		{ill, hs("a"), -1},
	}
	numeric := true
	for _, tc := range cases {
		if got, err := (FallbackLocale{}).Compare(tc.a, tc.b, []string{"de"}, &CollatorOptions{Numeric: &numeric, IgnorePunctuation: true}); err != nil || got != tc.want {
			t.Errorf("Fallback.Compare(%v, %v) = (%d, %v), want %d", tc.a, tc.b, got, err, tc.want)
		}
	}
	if got := compareUTF16([]uint16{1, 2}, []uint16{1, 2}); got != 0 {
		t.Fatalf("compareUTF16 equal = %d", got)
	}
}

// TestIcuCompareNilOptionsUsesRoot checks that a call without locales or
// options collates with the root collation, ordering a lone surrogate as an
// unassigned code point between the assigned characters and U+FFFD.
func TestIcuCompareNilOptionsUsesRoot(t *testing.T) {
	cases := []struct {
		a, b HostString
		want int
	}{
		{hs(""), hs(""), 0},
		{hs(""), hs("a"), -1},
		{hs("a"), hs("ab"), -1},
		{hs("B"), hs("a"), 1},
		{hs("a"), hs("B"), -1},
		{hs("abc"), hs("abd"), -1},
		{hs("\u212a"), hs("K"), 0},
		{hostfunc.HostStringFromUTF16([]uint16{'a', 0xD800}), hs("a"), 1},
		{hostfunc.HostStringFromUTF16([]uint16{0xD800}), hs("\U0001F600"), 1},
		{hostfunc.HostStringFromUTF16([]uint16{0xD800}), hs("\uFFFD"), -1},
		{hostfunc.HostStringFromUTF16([]uint16{0xD800}), hostfunc.HostStringFromUTF16([]uint16{0xDC00}), -1},
	}
	for _, tc := range cases {
		if got, err := (IcuLocale{}).Compare(tc.a, tc.b, nil, nil); err != nil || got != tc.want {
			t.Errorf("Icu.Compare(%v, %v, nil) = (%d, %v), want %d", tc.a, tc.b, got, err, tc.want)
		}
	}
}

func TestIcuCompareSensitivityAndCaseFirst(t *testing.T) {
	var icu IcuLocale
	cases := []struct {
		name string
		a, b string
		opts CollatorOptions
		want int
	}{
		{"primary less", "apple", "Banana", CollatorOptions{}, -1},
		{"primary greater", "b", "A", CollatorOptions{}, 1},
		{"prefix shorter", "a", "ab", CollatorOptions{}, -1},
		{"prefix longer", "AB", "a", CollatorOptions{}, 1},
		{"identical", "Same", "Same", CollatorOptions{}, 0},
		{"base ignores case", "Apple", "apple", CollatorOptions{Sensitivity: ptr(SensitivityBase)}, 0},
		{"accent ignores case", "Apple", "apple", CollatorOptions{Sensitivity: ptr(SensitivityAccent)}, 0},
		{"base still primary", "apple", "apples", CollatorOptions{Sensitivity: ptr(SensitivityBase)}, -1},
		{"case lower first by default", "a", "A", CollatorOptions{Sensitivity: ptr(SensitivityCase)}, -1},
		{"case upper second by default", "A", "a", CollatorOptions{Sensitivity: ptr(SensitivityCase)}, 1},
		{"variant lower first", "ab", "AB", CollatorOptions{Sensitivity: ptr(SensitivityVariant)}, -1},
		{"nil sensitivity breaks ties", "a", "A", CollatorOptions{}, -1},
		{"caseFirst upper", "A", "a", CollatorOptions{CaseFirst: ptr(CaseFirstUpper)}, -1},
		{"caseFirst upper reversed", "a", "A", CollatorOptions{CaseFirst: ptr(CaseFirstUpper)}, 1},
		{"caseFirst lower", "A", "a", CollatorOptions{CaseFirst: ptr(CaseFirstLower)}, 1},
		{"caseFirst lower reversed", "a", "A", CollatorOptions{CaseFirst: ptr(CaseFirstLower)}, -1},
		{"caseFirst false", "A", "a", CollatorOptions{CaseFirst: ptr(CaseFirstFalse)}, 1},
		{"caseFirst ignored by base", "A", "a", CollatorOptions{CaseFirst: ptr(CaseFirstUpper), Sensitivity: ptr(SensitivityBase)}, 0},
		{"tie on later rune", "aB", "ab", CollatorOptions{}, 1},
		{"kelvin sign is canonically K", "\u212a", "K", CollatorOptions{}, 0},
		{"punctuation counts by default", "a-b", "ab", CollatorOptions{}, -1},
		{"ignore punctuation", "a, b!", "ab", CollatorOptions{IgnorePunctuation: true, Sensitivity: ptr(SensitivityBase)}, 0},
		{"ignore punctuation still primary", "a-c", "ab", CollatorOptions{IgnorePunctuation: true}, 1},
		{"numeric false is textual", "item10", "item2", CollatorOptions{Numeric: ptr(false)}, -1},
	}
	for _, tc := range cases {
		opts := tc.opts
		got, err := icu.Compare(hs(tc.a), hs(tc.b), []string{"en"}, &opts)
		if err != nil || got != tc.want {
			t.Errorf("%s: Compare(%q, %q) = (%d, %v), want %d", tc.name, tc.a, tc.b, got, err, tc.want)
		}
	}
}

func TestIcuCompareNumeric(t *testing.T) {
	var icu IcuLocale
	cases := []struct {
		name string
		a, b string
		opts CollatorOptions
		want int
	}{
		{"shorter number first", "item2", "item10", CollatorOptions{}, -1},
		{"longer number second", "item10", "item2", CollatorOptions{}, 1},
		{"leading zeros ignored", "file010", "file9", CollatorOptions{}, 1},
		{"leading zeros equal", "a007", "a7", CollatorOptions{}, 0},
		{"all zeros equal", "00", "0", CollatorOptions{}, 0},
		{"same length digits", "12", "13", CollatorOptions{}, -1},
		{"same length digits greater", "31", "13", CollatorOptions{}, 1},
		{"equal digits then text", "a1b", "a1c", CollatorOptions{}, -1},
		{"trailing chars on a", "a1x", "a1", CollatorOptions{}, 1},
		{"trailing chars on b", "a1", "a1x", CollatorOptions{}, -1},
		{"identical", "v1.2.3", "v1.2.3", CollatorOptions{}, 0},
		{"empty vs digits", "", "1", CollatorOptions{}, -1},
		{"letter vs digit", "x", "1", CollatorOptions{}, 1},
		{"digit vs letter", "1", "x", CollatorOptions{}, -1},
		{"multi-segment", "1.10", "1.9", CollatorOptions{}, 1},
		{"acute before grave", "é1", "è1", CollatorOptions{}, -1},
		{"acute before grave reversed", "è1", "é1", CollatorOptions{}, 1},
		{"multibyte then number", "ü2", "ü10", CollatorOptions{}, -1},
		{"numeric with base case", "A2", "a2", CollatorOptions{Sensitivity: ptr(SensitivityBase)}, 0},
		{"numeric with variant case", "A2", "a2", CollatorOptions{Sensitivity: ptr(SensitivityVariant)}, 1},
		{"numeric with caseFirst upper", "A2", "a2", CollatorOptions{CaseFirst: ptr(CaseFirstUpper)}, -1},
		{"ignored comma still splits a digit run", "1,000", "999", CollatorOptions{IgnorePunctuation: true}, -1},
	}
	for _, tc := range cases {
		opts := tc.opts
		opts.Numeric = ptr(true)
		got, err := icu.Compare(hs(tc.a), hs(tc.b), nil, &opts)
		if err != nil || got != tc.want {
			t.Errorf("%s: numeric Compare(%q, %q) = (%d, %v), want %d", tc.name, tc.a, tc.b, got, err, tc.want)
		}
	}
}

func TestFallbackFormatting(t *testing.T) {
	var fb FallbackLocale
	dateCases := []struct {
		ms   float64
		kind DateKind
		want string
	}{
		{-1, DateKindDateTime, "1969-12-31T23:59:59.999Z"},
		{-62167219200001, DateKindDate, "-000001-12-31"},
		{-62167219200001, DateKindTime, "23:59:59.999Z"},
		{253402300800000, DateKindDate, "+010000-01-01"},
		{8.64e15 + 1, DateKindDate, "Invalid Date"},
		{math.Inf(-1), DateKindTime, "Invalid Date"},
	}
	for _, tc := range dateCases {
		// Time zones and other options are ignored by the fallback provider.
		got, err := fb.FormatDate(tc.ms, []string{"ja"}, DateOptions{Kind: tc.kind, TimeZone: ptr("Not/AZone"), Hour12: ptr(true)})
		if err != nil || got != tc.want {
			t.Errorf("Fallback FormatDate(%v, %d) = (%q, %v), want %q", tc.ms, tc.kind, got, err, tc.want)
		}
	}

	// Numbers follow JS Number.prototype.toString, ignoring options.
	numCases := []struct {
		in   float64
		want string
	}{
		{1, "1"},
		{-1.5, "-1.5"},
		{0.1, "0.1"},
		{1e6, "1000000"},
		{123456789012, "123456789012"},
		{-1e20, "-100000000000000000000"},
		{1e21, "1e+21"},
		{-1.5e21, "-1.5e+21"},
		{1e100, "1e+100"},
		{0.000001, "0.000001"},
		{1e-7, "1e-7"},
		{-1.5e-10, "-1.5e-10"},
		{5e-324, "5e-324"},
		{math.MaxFloat64, "1.7976931348623157e+308"},
	}
	for _, tc := range numCases {
		got, err := fb.FormatNumber(NumericNumber(tc.in), nil, NumberOptions{UseGrouping: GroupingAlways, SignDisplay: SignDisplayAlways, MinimumFractionDigits: 2})
		if err != nil || got != tc.want {
			t.Errorf("Fallback FormatNumber(%v) = (%q, %v), want %q", tc.in, got, err, tc.want)
		}
	}
	if got, _ := fb.FormatNumber(NumericBigInt("1234"), nil, NumberOptions{UseGrouping: GroupingAlways}); got != "1234" {
		t.Fatalf("Fallback BigInt = %q", got)
	}
}

func TestLocaleProviderInterface(t *testing.T) {
	// Both providers satisfy LocaleProvider, and constructors set the right kind.
	for _, p := range []LocaleProvider{IcuLocale{}, FallbackLocale{}} {
		if _, err := p.FormatNumber(NumericNumber(1), nil, NumberOptions{}); err != nil {
			t.Fatalf("%T FormatNumber: %v", p, err)
		}
	}
	if n := NumericNumber(2.5); n.Kind != NumericKindNumber || n.Number != 2.5 || n.BigInt != "" {
		t.Fatalf("NumericNumber = %#v", n)
	}
	if n := NumericBigInt("-9"); n.Kind != NumericKindBigInt || n.BigInt != "-9" || n.Number != 0 {
		t.Fatalf("NumericBigInt = %#v", n)
	}
	if p := ResolveLocaleProvider(IcuLocale{}); p != (IcuLocale{}) {
		t.Fatalf("ResolveLocaleProvider(Icu) = %#v", p)
	}
}
