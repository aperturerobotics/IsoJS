package date

import (
	"math"
	"testing"
	"time"
)

// ---------- test VM ----------

// fixedClock is a ClockProvider with a fixed now, a fixed UTC offset, and an optional error.
type fixedClock struct {
	now         float64
	offset      float64
	designation string
	err         error
}

func (c *fixedClock) NowMS() (float64, error) { return c.now, c.err }

func (c *fixedClock) UTCOffsetMS(float64) (float64, string) { return c.offset, c.designation }

// ---------- test helpers ----------

func sameNumber(a, b float64) bool {
	if math.IsNaN(a) || math.IsNaN(b) {
		return math.IsNaN(a) && math.IsNaN(b)
	}
	return a == b && math.Signbit(a) == math.Signbit(b)
}

const (
	// sampleUTC is 2020-01-15T10:30:45.123Z, a Wednesday.
	sampleUTC = 1_579_084_245_123.0
	// twoHoursMS is a +02:00 UTC offset in milliseconds.
	twoHoursMS = 2 * msPerHour
)

// utcMS returns the epoch milliseconds of a UTC calendar time (month is 1-12), independent of this package.
func utcMS(year, month, day, hour, minute, sec, ms int) float64 {
	return float64(time.Date(year, time.Month(month), day, hour, minute, sec, ms*int(time.Millisecond), time.UTC).UnixMilli())
}

// ---------- time model ----------

func TestTimeClip(t *testing.T) {
	cases := []struct {
		in, want float64
	}{
		{math.NaN(), math.NaN()},
		{math.Inf(1), math.NaN()},
		{math.Inf(-1), math.NaN()},
		{MaxTimeMS, MaxTimeMS},
		{-MaxTimeMS, -MaxTimeMS},
		{MaxTimeMS + 1, math.NaN()},
		{-MaxTimeMS - 1, math.NaN()},
		{1.9, 1},
		{-1.9, -1},
		{-0.5, 0},
		{math.Copysign(0, -1), 0},
	}
	for _, tc := range cases {
		if got := TimeClip(tc.in); !sameNumber(got, tc.want) {
			t.Errorf("TimeClip(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestISOStringAndDisplay(t *testing.T) {
	cases := []struct {
		t    float64
		want string
	}{
		{0, "1970-01-01T00:00:00.000Z"},
		{sampleUTC, "2020-01-15T10:30:45.123Z"},
		{-1, "1969-12-31T23:59:59.999Z"},
		{MaxTimeMS, "+275760-09-13T00:00:00.000Z"},
		{-MaxTimeMS, "-271821-04-20T00:00:00.000Z"},
		{-62_167_219_200_000, "0000-01-01T00:00:00.000Z"},
		{-62_198_755_200_000, "-000001-01-01T00:00:00.000Z"},
		{253_402_300_800_000, "+010000-01-01T00:00:00.000Z"},
		{utcMS(2020, 2, 29, 23, 59, 59, 999), "2020-02-29T23:59:59.999Z"},
	}
	for _, tc := range cases {
		if got := ISOString(tc.t); got != tc.want {
			t.Errorf("ISOString(%v) = %q, want %q", tc.t, got, tc.want)
		}
		if got := Display(tc.t); got != tc.want {
			t.Errorf("Display(%v) = %q, want %q", tc.t, got, tc.want)
		}
	}
	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if got := Display(bad); got != "Invalid Date" {
			t.Errorf("Display(%v) = %q, want Invalid Date", bad, got)
		}
	}
}

func TestCivilDaysRoundTrip(t *testing.T) {
	for _, dayNum := range []int64{-1_000_000, -719_468, -1, 0, 1, 18_276, 2_932_896, 100_000_000} {
		y, m, d := civilFromDays(dayNum)
		if back := daysFromCivil(y, m+1, d); back != dayNum {
			t.Errorf("round trip of day %d via (%d, %d, %d) = %d", dayNum, y, m, d, back)
		}
	}
	if got := daysFromCivil(2020, 1, 15); float64(got)*MSPerDay != utcMS(2020, 1, 15, 0, 0, 0, 0) {
		t.Errorf("daysFromCivil(2020, 1, 15) = %d", got)
	}
	if !math.IsNaN(makeDay(maxCivilYearMagnitude+1, 0, 1)) || !math.IsNaN(makeDay(0, math.NaN(), 1)) {
		t.Error("makeDay should be NaN for out-of-range years and non-finite components")
	}
	if !math.IsNaN(makeDate(1e305, 0)) || !math.IsNaN(makeDate(math.Inf(1), 0)) {
		t.Error("makeDate should be NaN for non-finite results")
	}
	if !math.IsNaN(makeTime(1, math.Inf(1), 0, 0)) {
		t.Error("makeTime should be NaN for non-finite components")
	}
	if got := makeTime(1.9, 2.9, 3.9, 4.9); got != msPerHour+2*msPerMinute+3*msPerSecond+4 {
		t.Errorf("makeTime truncation = %v", got)
	}
	if !math.IsNaN(localTime(math.NaN(), nil)) || !math.IsNaN(utc(math.Inf(1), nil)) {
		t.Error("localTime/utc should propagate non-finite times")
	}
}

func TestFromComponents(t *testing.T) {
	cases := []struct {
		name string
		in   []float64
		want float64
	}{
		{"no components", nil, math.NaN()},
		{"year only", []float64{2020}, utcMS(2020, 1, 1, 0, 0, 0, 0)},
		{"two-digit year", []float64{99}, utcMS(1999, 1, 1, 0, 0, 0, 0)},
		{"year zero", []float64{0, 5}, utcMS(1900, 6, 1, 0, 0, 0, 0)},
		{"fractional two-digit year", []float64{99.9, 11, 31}, utcMS(1999, 12, 31, 0, 0, 0, 0)},
		{"year 100 is literal", []float64{100, 0}, -59_011_459_200_000},
		{"negative year", []float64{-1, 0}, -62_198_755_200_000},
		{"all seven", []float64{2020, 0, 15, 10, 30, 45, 123}, sampleUTC},
		{"month overflow", []float64{2020, 13, 1}, utcMS(2021, 2, 1, 0, 0, 0, 0)},
		{"negative month", []float64{2020, -1, 1}, utcMS(2019, 12, 1, 0, 0, 0, 0)},
		{"day zero", []float64{2020, 2, 0}, utcMS(2020, 2, 29, 0, 0, 0, 0)},
		{"hour overflow", []float64{2020, 0, 1, 25}, utcMS(2020, 1, 2, 1, 0, 0, 0)},
		{"NaN year", []float64{math.NaN(), 0}, math.NaN()},
		{"infinite month", []float64{2020, math.Inf(1)}, math.NaN()},
		{"huge year", []float64{1e9, 0}, math.NaN()},
	}
	for _, tc := range cases {
		if got := FromComponents(tc.in); !sameNumber(got, tc.want) {
			t.Errorf("%s: FromComponents(%v) = %v, want %v", tc.name, tc.in, got, tc.want)
		}
	}
}

// ---------- clocks and offsets ----------

func TestSystemClock(t *testing.T) {
	before := float64(time.Now().UnixMilli())
	now := SystemNowMS()
	after := float64(time.Now().UnixMilli())
	if now < before || now > after {
		t.Fatalf("SystemNowMS() = %v, want within [%v, %v]", now, before, after)
	}

	_, wantOffset := time.Unix(0, 0).In(time.Local).Zone()
	offset, name := SystemUTCOffsetMS(0)
	if offset != float64(wantOffset)*msPerSecond || name == "" {
		t.Fatalf("SystemUTCOffsetMS(0) = (%v, %q), want offset %v", offset, name, wantOffset*1000)
	}
	// Extreme time values are clamped rather than overflowing.
	for _, extreme := range []float64{MaxTimeMS * 10, -MaxTimeMS * 10} {
		if off, zone := SystemUTCOffsetMS(extreme); math.Abs(off) > MaxOffsetMS || zone == "" {
			t.Errorf("SystemUTCOffsetMS(%v) = (%v, %q)", extreme, off, zone)
		}
	}
}

func TestClockUTCOffsetMS(t *testing.T) {
	cases := []struct {
		name       string
		offset     float64
		zone       string
		wantOffset float64
		wantZone   string
	}{
		{"passthrough", twoHoursMS, "EET", twoHoursMS, "EET"},
		{"NaN falls back to UTC", math.NaN(), "XYZ", 0, "UTC"},
		{"infinite falls back to UTC", math.Inf(-1), "XYZ", 0, "UTC"},
		{"clamped high", MaxOffsetMS + 1, "HI", MaxOffsetMS, "HI"},
		{"clamped low", -MaxOffsetMS - 1, "LO", -MaxOffsetMS, "LO"},
	}
	for _, tc := range cases {
		clock := &fixedClock{offset: tc.offset, designation: tc.zone}
		gotOffset, gotZone := ClockUTCOffsetMS(0, clock)
		if gotOffset != tc.wantOffset || gotZone != tc.wantZone {
			t.Errorf("%s: ClockUTCOffsetMS = (%v, %q), want (%v, %q)", tc.name, gotOffset, gotZone, tc.wantOffset, tc.wantZone)
		}
	}
}

// ---------- Setup and Date objects ----------

// ---------- Date constructor ----------

// ---------- Date statics ----------

// ---------- getters ----------

// ---------- setters ----------

// ---------- string formatting ----------

// ---------- toLocale*String ----------

// ---------- parsing ----------

func TestParseISO(t *testing.T) {
	clock := &fixedClock{offset: twoHoursMS, designation: "EET"}
	cases := []struct {
		in   string
		want float64
	}{
		{"2020", utcMS(2020, 1, 1, 0, 0, 0, 0)},
		{"2020-02", utcMS(2020, 2, 1, 0, 0, 0, 0)},
		{"2020-02-29", utcMS(2020, 2, 29, 0, 0, 0, 0)},
		{"2019-02-29", utcMS(2019, 3, 1, 0, 0, 0, 0)},
		{"2020Z", utcMS(2020, 1, 1, 0, 0, 0, 0)},
		{"2020-01-15T10:30:45.123Z", sampleUTC},
		{"2020-01-15t10:30:45.123z", sampleUTC},
		{"2020-01-15T10:30Z", utcMS(2020, 1, 15, 10, 30, 0, 0)},
		{"2020-01-15T10:30:45Z", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"2020-01-15T10:30:45.1Z", utcMS(2020, 1, 15, 10, 30, 45, 100)},
		{"2020-01-15T10:30:45.12Z", utcMS(2020, 1, 15, 10, 30, 45, 120)},
		{"2020-01-15T10:30:45.123456Z", sampleUTC},
		{"2020-01-15T24:00:00.000Z", utcMS(2020, 1, 16, 0, 0, 0, 0)},
		{"2020-01-15T24:00Z", utcMS(2020, 1, 16, 0, 0, 0, 0)},
		{"2020-01-15T10:30:45+05:30", utcMS(2020, 1, 15, 5, 0, 45, 0)},
		{"2020-01-15T10:30:45-0800", utcMS(2020, 1, 15, 18, 30, 45, 0)},
		{"2020-01-15T12:30:45.123", sampleUTC},
		{"2020-01-15T12:30", utcMS(2020, 1, 15, 10, 30, 0, 0)},
		{"+002020-01-15T10:30:45.123Z", sampleUTC},
		{"+275760-09-13T00:00:00.000Z", MaxTimeMS},
		{"-271821-04-20T00:00:00.000Z", -MaxTimeMS},
		{"-000001-01-01T00:00:00Z", -62_198_755_200_000},
		{"0000-01-01T00:00:00Z", -62_167_219_200_000},
		// Rejected or out of range.
		{"+275760-09-13T00:00:00.001Z", math.NaN()},
		{"-271821-04-19T23:59:59.999Z", math.NaN()},
		{"-000000-01-01T00:00:00Z", math.NaN()},
		{"2020-13-01", math.NaN()},
		{"2020-00-01", math.NaN()},
		{"2020-01-32", math.NaN()},
		{"2020-01-00", math.NaN()},
		{"2020-01-15T25:00Z", math.NaN()},
		{"2020-01-15T10:60Z", math.NaN()},
		{"2020-01-15T10:30:60Z", math.NaN()},
		{"2020-01-15T24:00:01Z", math.NaN()},
		{"2020-01-15T24:00:00.001Z", math.NaN()},
		{"2020-01-15T10:30:45+24:00", math.NaN()},
		{"2020-01-15T10:30:45+05:60", math.NaN()},
		{"2020-01-15T10:30:45+5", math.NaN()},
		{"2020-01-15T10", math.NaN()},
		{"2020-01-15T10:3", math.NaN()},
		{"2020-01-15T10:30:4", math.NaN()},
		{"2020-01-15T10:30:45.Z", math.NaN()},
		{"2020-01-15T10:30:45.123Zjunk", math.NaN()},
		{"+2020-01-15", math.NaN()},
		{"2020-1-15T00:00Z", math.NaN()},
		{"", math.NaN()},
	}
	for _, tc := range cases {
		if got := Parse(tc.in, clock); !sameNumber(got, tc.want) {
			t.Errorf("Parse(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestParseLegacy(t *testing.T) {
	clock := &fixedClock{offset: twoHoursMS, designation: "EET"}
	local := func(year, month, day, hour, minute, sec int) float64 {
		return utcMS(year, month, day, hour, minute, sec, 0) - twoHoursMS
	}
	cases := []struct {
		in   string
		want float64
	}{
		{"Wed, 15 Jan 2020 10:30:45 GMT", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"Wed Jan 15 2020 12:30:45 GMT+0200 (Eastern European Time)", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"Wed Jan 15 2020 05:30:45 UTC-0500", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"Jan 15 2020 05:30:45 -0500", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"Jan 15 2020 15:30:45 +5", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"Jan 15 2020 10:30:45.5 GMT", utcMS(2020, 1, 15, 10, 30, 45, 500)},
		{"Jan 15 2020 10:30:45.123 GMT", utcMS(2020, 1, 15, 10, 30, 45, 123)},
		{"15 Jan 2020 05:30:45 EST", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"15 Jan 2020 06:30:45 EDT", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"15 Jan 2020 04:30:45 CST", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"15 Jan 2020 05:30:45 CDT", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"15 Jan 2020 03:30:45 MST", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"15 Jan 2020 04:30:45 MDT", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"15 Jan 2020 02:30:45 PST", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"15 Jan 2020 03:30:45 PDT", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"15 Jan 2020 10:30:45 Z", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"15 Jan 2020 10:30:45 UT", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"Jan 15 2020", local(2020, 1, 15, 0, 0, 0)},
		{"January 15, 2020", local(2020, 1, 15, 0, 0, 0)},
		{"Sept. 5, 2020", local(2020, 9, 5, 0, 0, 0)},
		{"January 15, 2020 10:30:45 PM", local(2020, 1, 15, 22, 30, 45)},
		{"January 15, 2020 12:00 AM", local(2020, 1, 15, 0, 0, 0)},
		{"January 15, 2020 12:00 PM", local(2020, 1, 15, 12, 0, 0)},
		{"Thursday, 15 January 2020 (a (nested) comment)", local(2020, 1, 15, 0, 0, 0)},
		{"1/15/2020", local(2020, 1, 15, 0, 0, 0)},
		{"1/15/20", local(2020, 1, 15, 0, 0, 0)},
		{"1/15/99", local(1999, 1, 15, 0, 0, 0)},
		{"1/15", local(2001, 1, 15, 0, 0, 0)},
		{"2020/01/15", local(2020, 1, 15, 0, 0, 0)},
		{"2020/01/15 10:30", local(2020, 1, 15, 10, 30, 0)},
		{"2020-1-5", local(2020, 1, 5, 0, 0, 0)},
		{"2020-1-5 10:30:45", local(2020, 1, 5, 10, 30, 45)},
		{"Jan 2020", local(2020, 1, 1, 0, 0, 0)},
		{"2020-01-1", local(2020, 1, 1, 0, 0, 0)},
		{"20-01-15", local(20, 1, 15, 0, 0, 0)},
		{"  Jan 15 2020  ", local(2020, 1, 15, 0, 0, 0)},
		// Rejected.
		{"not a date", math.NaN()},
		{"13:00 PM Jan 1 2020", math.NaN()},
		{"Jan 32 2020", math.NaN()},
		{"Jan Feb 2020", math.NaN()},
		{"Jan 15 2020 10:61", math.NaN()},
		{"Jan 15 2020 10:30:61", math.NaN()},
		{"Jan 15 2020 25:00", math.NaN()},
		{"1/2020", math.NaN()},
		{"2020/01", math.NaN()},
		{"1/", math.NaN()},
		{"1/15/", math.NaN()},
		{"10:", math.NaN()},
		{"Jan 15 2020 10:30:", math.NaN()},
		{"2020-1-", math.NaN()},
		{"2020-1-x", math.NaN()},
		{"Jan 15 2020 +", math.NaN()},
		{"Jan 15 2020 -0500", math.NaN()},
		{"13/15/2020", math.NaN()},
		{"2020", utcMS(2020, 1, 1, 0, 0, 0, 0)},
		{"Jan 15 2020 #", math.NaN()},
		{"Jan 15 2020 1 2", math.NaN()},
		{"15", math.NaN()},
	}
	for _, tc := range cases {
		if got := Parse(tc.in, clock); !sameNumber(got, tc.want) {
			t.Errorf("Parse(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestParseUsesHostClockWithoutProvider(t *testing.T) {
	want := float64(time.Date(2020, 1, 15, 12, 30, 0, 0, time.Local).UnixMilli())
	if got := Parse("2020-01-15T12:30", nil); got != want {
		t.Fatalf("Parse(local, host clock) = %v, want %v", got, want)
	}
}

// ---------- ReadLocaleArgs ----------

// ---------- remaining branches ----------

func TestLocaleErrorError(t *testing.T) {
	for _, err := range []*LocaleError{NewRangeError("range message"), NewTypeError("type message"), {}} {
		var e error = err
		if e.Error() != err.Message {
			t.Errorf("Error() = %q, want %q", e.Error(), err.Message)
		}
	}
	if NewRangeError("x").Kind != LocaleRangeError || NewTypeError("x").Kind != LocaleTypeError {
		t.Error("constructors set the wrong kind")
	}
}

func TestEuclideanIntegerDivision(t *testing.T) {
	cases := []struct{ a, b, q, r int64 }{
		{7, 2, 3, 1},
		{-7, 2, -4, 1},
		{7, -2, -3, 1},
		{-7, -2, 4, 1},
		{-6, -2, 3, 0},
		{6, -4, -1, 2},
	}
	for _, tc := range cases {
		if q := divEuclidInt64(tc.a, tc.b); q != tc.q {
			t.Errorf("divEuclidInt64(%d, %d) = %d, want %d", tc.a, tc.b, q, tc.q)
		}
		if r := remEuclidInt64(tc.a, tc.b); r != tc.r {
			t.Errorf("remEuclidInt64(%d, %d) = %d, want %d", tc.a, tc.b, r, tc.r)
		}
	}
}

func TestParseLegacyEdgeCases(t *testing.T) {
	clock := &fixedClock{offset: twoHoursMS, designation: "EET"}
	local := func(year, month, day int) float64 {
		return utcMS(year, month, day, 0, 0, 0, 0) - twoHoursMS
	}
	cases := []struct {
		in   string
		want float64
	}{
		// A zone word followed by a one- or two-digit hour offset.
		{"Jan 15 2020 15:30:45 GMT+5", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		{"Jan 15 2020 05:30:45 UTC-05", utcMS(2020, 1, 15, 10, 30, 45, 0)},
		// A leading number in 1..12 is the month when no month name is given.
		{"5 15 2020", local(2020, 5, 15)},
		{"12 31 1999", local(1999, 12, 31)},
		// A wide number no greater than 31 after the year is the day.
		{"Jan 2020 015", local(2020, 1, 15)},
		// A digit run too long for int64 saturates and yields an invalid time.
		{"Jan 15 99999999999999999999", math.NaN()},
	}
	for _, tc := range cases {
		if got := Parse(tc.in, clock); !sameNumber(got, tc.want) {
			t.Errorf("Parse(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
	toks, ok := tokenizeLegacy("99999999999999999999")
	if !ok || len(toks) != 1 || toks[0].num != math.MaxInt64 || toks[0].width != 20 {
		t.Errorf("tokenizeLegacy(overflow) = (%+v, %v)", toks, ok)
	}
}

// TestDayAndTimeExact checks that day, timeWithinDay and dayAndTime agree
// with exact floor division at the edges of the time value range, across
// zero and at day boundaries, where a floating point quotient can round
// to the next day.
func TestDayAndTimeExact(t *testing.T) {
	for _, ms := range []int64{0, 1, -1, 86_399_999, 86_400_000, -86_400_000, -86_400_001,
		8_640_000_000_000_000, -8_640_000_000_000_000, 8_639_999_999_999_999, -8_639_999_999_999_999} {
		// Floor division by hand, independent of divEuclidInt64.
		wantDay := ms / 86_400_000
		if ms%86_400_000 != 0 && ms < 0 {
			wantDay--
		}
		wantTime := ms - wantDay*86_400_000

		d, w := dayAndTime(float64(ms))
		if d != wantDay || w != wantTime || day(float64(ms)) != float64(wantDay) || timeWithinDay(float64(ms)) != float64(wantTime) {
			t.Errorf("%d: dayAndTime %d %d, day %v, timeWithinDay %v; want %d %d", ms, d, w, day(float64(ms)), timeWithinDay(float64(ms)), wantDay, wantTime)
		}
	}

	// A fractional value keeps the floating point split.
	if d, w := dayAndTime(-0.5); d != -1 || w != 86_399_999 {
		t.Errorf("-0.5: dayAndTime %d %d", d, w)
	}
}
