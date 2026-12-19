package date

import (
	"fmt"
	"math"
	"time"
)

const (
	msPerSecond = 1_000.0
	msPerMinute = 60_000.0
	msPerHour   = 3_600_000.0
	// MSPerDay is the number of milliseconds in one ECMAScript day.
	MSPerDay = 86_400_000.0
	// MaxTimeMS is the maximum magnitude of a clipped ECMAScript time value (±8.64e15 ms).
	MaxTimeMS = 8.64e15
	// MaxOffsetMS is the maximum supported timezone offset magnitude (±18:00:00).
	MaxOffsetMS = 64_800_000.0
	// maxHostOffsetSecs clamps host timezone lookups to the ECMAScript epoch span.
	maxHostOffsetSecs = 8.64e12
	// maxCivilYearMagnitude prevents overflow in MakeDay before TimeClip.
	maxCivilYearMagnitude = 400_000.0
	// maxDateCtorArgs is the maximum number of numeric components read by Date(...) and Date.UTC(...).
	maxDateCtorArgs = 7
)

var (
	dayNames = [7]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
	months   = [12]string{
		"Jan", "Feb", "Mar", "Apr", "May", "Jun",
		"Jul", "Aug", "Sep", "Oct", "Nov", "Dec",
	}
)

// ---------- time model ----------

func isFinite(x float64) bool {
	return !math.IsNaN(x) && !math.IsInf(x, 0)
}

func remEuclidFloat(a, b float64) float64 {
	r := math.Mod(a, b)
	if r < 0 {
		r += math.Abs(b)
	}
	return r
}

func divEuclidInt64(a, b int64) int64 {
	q := a / b
	if a%b < 0 {
		if b > 0 {
			q--
		} else {
			q++
		}
	}
	return q
}

func remEuclidInt64(a, b int64) int64 {
	r := a % b
	if r < 0 {
		if b > 0 {
			r += b
		} else {
			r -= b
		}
	}
	return r
}

// dayAndTime splits the time value t into its day number since the epoch
// and the milliseconds within that day. An integral t, which every clipped
// time value is, splits exactly in int64; any other t divides in floating
// point, where math.Mod dominated the date getters' profile.
func dayAndTime(t float64) (int64, int64) {
	if ti := int64(t); float64(ti) == t {
		d := divEuclidInt64(ti, msPerDayInt)
		return d, ti - d*msPerDayInt
	}
	return int64(math.Floor(t / MSPerDay)), int64(remEuclidFloat(t, MSPerDay))
}

// msPerDayInt is MSPerDay as an integer, for dayAndTime.
const msPerDayInt = 86_400_000

// day returns the day number of the time value t, as dayAndTime splits it.
func day(t float64) float64 {
	if ti := int64(t); float64(ti) == t {
		return float64(divEuclidInt64(ti, msPerDayInt))
	}
	return math.Floor(t / MSPerDay)
}

// timeWithinDay returns the milliseconds of t within its day, as
// dayAndTime splits it.
func timeWithinDay(t float64) float64 {
	if ti := int64(t); float64(ti) == t {
		return float64(remEuclidInt64(ti, msPerDayInt))
	}
	return remEuclidFloat(t, MSPerDay)
}

// daysFromCivil returns days since the Unix epoch for a proleptic Gregorian date (month 1-12).
func daysFromCivil(y, m, d int64) int64 {
	// Count days in 400-year eras, with the year starting in March so that leap
	// days fall at its end.
	if m <= 2 {
		y--
	}
	era := divEuclidInt64(y, 400)
	yoe := y - era*400
	mp := (m + 9) % 12
	doy := (153*mp+2)/5 + d - 1
	doe := yoe*365 + yoe/4 - yoe/100 + doy
	return era*146_097 + doe - 719_468
}

// civilFromDays converts a day number since the Unix epoch into (year, month 0-11, date 1-31).
func civilFromDays(z int64) (int64, int64, int64) {
	// Split the day count into 400-year eras and the day within the era.
	z += 719_468
	era := divEuclidInt64(z, 146_097)
	doe := z - era*146_097
	yoe := (doe - doe/1460 + doe/36_524 - doe/146_096) / 365
	y := yoe + era*400
	doy := doe - (365*yoe + yoe/4 - yoe/100)
	mp := (5*doy + 2) / 153
	d := doy - (153*mp+2)/5 + 1

	// Convert the March-based month to a calendar month, and move January and
	// February to the next year.
	var m int64
	if mp < 10 {
		m = mp + 3
	} else {
		m = mp - 9
	}
	if m <= 2 {
		y++
	}
	return y, m - 1, d
}

// calendarFields holds the decomposed calendar components of a finite time value.
type calendarFields struct {
	year    int64
	month   int64
	date    int64
	hours   int64
	minutes int64
	seconds int64
	ms      int64
	weekday int64
}

// fields decomposes a finite millisecond timestamp into calendar components.
func fields(t float64) calendarFields {
	d, w := dayAndTime(t)
	year, month, date := civilFromDays(d)
	return calendarFields{
		year:    year,
		month:   month,
		date:    date,
		hours:   w / 3_600_000,
		minutes: (w / 60_000) % 60,
		seconds: (w / 1_000) % 60,
		ms:      w % 1_000,
		weekday: remEuclidInt64(d+4, 7),
	}
}

func integer(x float64) float64 {
	return math.Trunc(x) + 0.0
}

// makeTime computes the ECMAScript MakeTime abstract operation.
func makeTime(h, m, s, ms float64) float64 {
	if !isFinite(h) || !isFinite(m) || !isFinite(s) || !isFinite(ms) {
		return math.NaN()
	}
	return integer(h)*msPerHour + integer(m)*msPerMinute + integer(s)*msPerSecond + integer(ms)
}

// makeDay computes the ECMAScript MakeDay abstract operation.
func makeDay(year, month, date float64) float64 {
	// Reject non-finite arguments, carry whole years out of the month, reject a
	// year outside the supported range, then add the days of the first day of the
	// month and the date.
	if !isFinite(year) || !isFinite(month) || !isFinite(date) {
		return math.NaN()
	}
	y, m, dt := integer(year), integer(month), integer(date)
	ym := y + math.Floor(m/12.0)
	if math.Abs(ym) > maxCivilYearMagnitude {
		return math.NaN()
	}
	mn := remEuclidFloat(m, 12.0)
	days := float64(daysFromCivil(int64(ym), int64(mn)+1, 1))
	return days + dt - 1.0
}

// makeDate computes the ECMAScript MakeDate abstract operation.
func makeDate(dayNum, timeVal float64) float64 {
	if !isFinite(dayNum) || !isFinite(timeVal) {
		return math.NaN()
	}
	tv := dayNum*MSPerDay + timeVal
	if !isFinite(tv) {
		return math.NaN()
	}
	return tv
}

// TimeClip implements the ECMAScript TimeClip abstract operation.
func TimeClip(t float64) float64 {
	if !isFinite(t) || math.Abs(t) > MaxTimeMS {
		return math.NaN()
	}
	return integer(t)
}

// ---------- local time ----------

// SystemUTCOffsetMS returns the host time zone's offset from UTC in milliseconds
// at UTC timestamp t along with its zone designation.
func SystemUTCOffsetMS(t float64) (float64, string) {
	// Clamp the timestamp to the host offset range, then look up the host zone
	// offset and name, using UTC when the host gives no name.
	secsFloat := math.Floor(t / msPerSecond)
	if secsFloat < -maxHostOffsetSecs {
		secsFloat = -maxHostOffsetSecs
	} else if secsFloat > maxHostOffsetSecs {
		secsFloat = maxHostOffsetSecs
	}
	name, offsetSecs := time.Unix(int64(secsFloat), 0).In(time.Local).Zone()
	if name == "" {
		name = "UTC"
	}
	return float64(offsetSecs) * msPerSecond, name
}

// SystemNowMS returns the host clock in milliseconds since the Unix epoch.
func SystemNowMS() float64 {
	return float64(time.Now().UnixMilli())
}

// ClockUTCOffsetMS returns a sanitized UTC offset in milliseconds from a ClockProvider.
// Non-finite offsets fall back to UTC (0, "UTC") and finite offsets are clamped to ±MaxOffsetMS.
func ClockUTCOffsetMS(t float64, clock ClockProvider) (float64, string) {
	offset, designation := clock.UTCOffsetMS(t)
	if !isFinite(offset) {
		return 0, "UTC"
	}
	if offset < -MaxOffsetMS {
		offset = -MaxOffsetMS
	} else if offset > MaxOffsetMS {
		offset = MaxOffsetMS
	}
	return offset, designation
}

func offsetAt(t float64, clock ClockProvider) (float64, string) {
	if clock != nil {
		return ClockUTCOffsetMS(t, clock)
	}
	return SystemUTCOffsetMS(t)
}

func localTime(t float64, clock ClockProvider) float64 {
	if !isFinite(t) {
		return math.NaN()
	}
	offset, _ := offsetAt(t, clock)
	return t + offset
}

// utc converts a local time value back to UTC using a two-step offset lookup.
func utc(t float64, clock ClockProvider) float64 {
	// Reject a non-finite time, then subtract the offset found at the time, and
	// again at the corrected guess.
	if !isFinite(t) {
		return math.NaN()
	}
	off1, _ := offsetAt(t, clock)
	guess := t - off1
	off2, _ := offsetAt(guess, clock)
	return t - off2
}

// ---------- formatting ----------

func yearText(y int64) string {
	if y < 0 {
		return fmt.Sprintf("-%04d", -y)
	}
	return fmt.Sprintf("%04d", y)
}

// ISOString formats a finite timestamp as an ECMAScript ISO-8601 UTC string.
func ISOString(t float64) string {
	f := fields(t)
	var year string
	switch {
	case f.year >= 0 && f.year <= 9999:
		year = fmt.Sprintf("%04d", f.year)
	case f.year < 0:
		year = fmt.Sprintf("-%06d", -f.year)
	default:
		year = fmt.Sprintf("+%06d", f.year)
	}
	return fmt.Sprintf(
		"%s-%02d-%02dT%02d:%02d:%02d.%03dZ",
		year, f.month+1, f.date, f.hours, f.minutes, f.seconds, f.ms,
	)
}

// Display returns the deterministic string form of a Date time value: ISO-8601 in UTC, or "Invalid Date".
func Display(t float64) string {
	if isFinite(t) {
		return ISOString(t)
	}
	return "Invalid Date"
}

// utcString formats a finite timestamp in RFC 2822 / Date.prototype.toUTCString format.
func utcString(t float64) string {
	f := fields(t)
	return fmt.Sprintf(
		"%s, %02d %s %s %02d:%02d:%02d GMT",
		dayNames[f.weekday], f.date, months[f.month], yearText(f.year),
		f.hours, f.minutes, f.seconds,
	)
}

// dateString formats the local calendar date for Date.prototype.toDateString.
func dateString(t float64, clock ClockProvider) string {
	f := fields(localTime(t, clock))
	return fmt.Sprintf("%s %s %02d %s", dayNames[f.weekday], months[f.month], f.date, yearText(f.year))
}

func zoneName(designation string, offset float64) string {
	switch designation {
	case "UTC", "UCT", "Zulu", "Z":
		return "Coordinated Universal Time"
	case "GMT":
		if offset == 0 {
			return "Greenwich Mean Time"
		}
		return designation
	default:
		return designation
	}
}

// timeString formats the local time-of-day and zone offset for Date.prototype.toTimeString.
func timeString(t float64, clock ClockProvider) string {
	// Format the local time and the offset as GMT+hhmm, with the zone name.
	offset, designation := offsetAt(t, clock)
	f := fields(t + offset)
	mins := int64(offset / msPerMinute)
	sign := '+'
	absMins := mins
	if mins < 0 {
		sign = '-'
		absMins = -mins
	}
	return fmt.Sprintf(
		"%02d:%02d:%02d GMT%c%02d%02d (%s)",
		f.hours, f.minutes, f.seconds, sign, absMins/60, absMins%60, zoneName(designation, offset),
	)
}

// ---------- built-ins ----------

// DateTimeOptions lists the Intl.DateTimeFormat option names in ECMAScript read order.
var DateTimeOptions = []string{
	"localeMatcher",
	"calendar",
	"numberingSystem",
	"hour12",
	"hourCycle",
	"timeZone",
	"weekday",
	"era",
	"year",
	"month",
	"day",
	"dayPeriod",
	"hour",
	"minute",
	"second",
	"fractionalSecondDigits",
	"timeZoneName",
	"formatMatcher",
	"dateStyle",
	"timeStyle",
}

var dateGetters = [16]string{
	"getFullYear",
	"getMonth",
	"getDate",
	"getDay",
	"getHours",
	"getMinutes",
	"getSeconds",
	"getMilliseconds",
	"getUTCFullYear",
	"getUTCMonth",
	"getUTCDate",
	"getUTCDay",
	"getUTCHours",
	"getUTCMinutes",
	"getUTCSeconds",
	"getUTCMilliseconds",
}

type setterSpec struct {
	name   string
	length int
}

var dateSetters = [15]setterSpec{
	{"setTime", 1},
	{"setMilliseconds", 1},
	{"setUTCMilliseconds", 1},
	{"setSeconds", 2},
	{"setUTCSeconds", 2},
	{"setMinutes", 3},
	{"setUTCMinutes", 3},
	{"setHours", 4},
	{"setUTCHours", 4},
	{"setDate", 1},
	{"setUTCDate", 1},
	{"setMonth", 2},
	{"setUTCMonth", 2},
	{"setFullYear", 3},
	{"setUTCFullYear", 3},
}

// FromComponents combines up to 7 calendar components (year, month, date, hours,
// minutes, seconds, ms) as new Date(...) and Date.UTC(...) do, mapping years 0..99 to 1900..1999.
func FromComponents(nums []float64) float64 {
	// Read each component, with a default when absent, and map two-digit years to
	// the 1900s, then build the date.
	get := func(i int, def float64) float64 {
		if i < len(nums) {
			return nums[i]
		}
		return def
	}
	y := get(0, math.NaN())
	if !math.IsNaN(y) {
		yi := integer(y)
		if yi >= 0 && yi <= 99 {
			y = 1900.0 + yi
		}
	}
	dayn := makeDay(y, get(1, 0), get(2, 1))
	return makeDate(dayn, makeTime(get(3, 0), get(4, 0), get(5, 0), get(6, 0)))
}
