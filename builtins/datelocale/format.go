package datelocale

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/aperturerobotics/isojs/locale/cldr"
)

// ClockProvider supplies a custom UTC offset in milliseconds for an instant
// when no explicit timeZone option is provided.
type ClockProvider interface {
	// UTCOffsetMs returns the UTC offset in milliseconds at the instant epochMs.
	UTCOffsetMs(epochMs float64) float64
}

// DateFields identifies the date-side field combination selected for formatting.
type DateFields uint8

const (
	// DateFieldsNone means no date-side field.
	DateFieldsNone DateFields = iota
	// DateFieldsY means the year.
	DateFieldsY
	// DateFieldsM means the month.
	DateFieldsM
	// DateFieldsYM means the year and month.
	DateFieldsYM
	// DateFieldsD means the day.
	DateFieldsD
	// DateFieldsMD means the month and day.
	DateFieldsMD
	// DateFieldsYMD means the year, month, and day.
	DateFieldsYMD
	// DateFieldsE means the weekday.
	DateFieldsE
	// DateFieldsDE means the day and weekday.
	DateFieldsDE
	// DateFieldsMDE means the month, day, and weekday.
	DateFieldsMDE
	// DateFieldsYMDE means the year, month, day, and weekday.
	DateFieldsYMDE
)

// IsCalendarPeriod reports whether df represents a year, month, or year-month
// period that widens to YMD when combined with time or zone fields.
func (df DateFields) IsCalendarPeriod() bool {
	return df == DateFieldsY || df == DateFieldsM || df == DateFieldsYM
}

// dateFieldSet is the set of date-side fields requested for formatting.
type dateFieldSet uint8

const (
	// fieldYear is set when either the era or the year is requested, because the
	// era only appears alongside a year.
	fieldYear dateFieldSet = 1 << iota
	// fieldMonth is set when the month is requested.
	fieldMonth
	// fieldDay is set when the day is requested.
	fieldDay
	// fieldWeekday is set when the weekday is requested.
	fieldWeekday
)

// SelectDateFields maps the requested date-side booleans to a DateFields set.
// Era implies a year field because era only appears alongside a year.
func SelectDateFields(era, year, month, day, weekday bool) DateFields {
	// Collect the requested fields into a set.
	var set dateFieldSet
	if era || year {
		set |= fieldYear
	}
	if month {
		set |= fieldMonth
	}
	if day {
		set |= fieldDay
	}
	if weekday {
		set |= fieldWeekday
	}
	switch set {
	case 0:
		return DateFieldsNone
	case fieldYear:
		return DateFieldsY
	case fieldMonth:
		return DateFieldsM
	case fieldYear | fieldMonth:
		return DateFieldsYM
	case fieldDay:
		return DateFieldsD
	case fieldMonth | fieldDay:
		return DateFieldsMD
	case fieldYear | fieldDay, fieldYear | fieldMonth | fieldDay:
		return DateFieldsYMD
	case fieldWeekday:
		return DateFieldsE
	case fieldDay | fieldWeekday:
		return DateFieldsDE
	case fieldMonth | fieldWeekday, fieldMonth | fieldDay | fieldWeekday:
		return DateFieldsMDE
	default:
		return DateFieldsYMDE
	}
}

// CalendarAlgorithm normalizes known ECMA-402 calendar names and aliases.
// Unknown values return ("", false) and are ignored during formatting.
func CalendarAlgorithm(value string) (string, bool) {
	switch value {
	case "buddhist", "chinese", "coptic", "dangi", "ethiopic",
		"hebrew", "indian", "islamic", "islamic-umalqura",
		"islamic-tbla", "islamic-rgsa", "iso8601", "japanese",
		"persian", "roc":
		return value, true
	case "ethioaa", "ethiopic-amete-alem":
		return "ethioaa", true
	case "gregory", "gregorian":
		return "gregory", true
	case "islamic-civil", "islamicc":
		return "islamic-civil", true
	default:
		return "", false
	}
}

// Format formats instant t (milliseconds since Unix epoch) using the given
// locale tags and resolved DateOptions in the host's local time zone unless
// options.TimeZone is set.
func Format(t float64, tags []string, options *DateOptions) (string, error) {
	return FormatWithClock(t, tags, options, nil)
}

// FormatWithClock formats instant t as ICU4X's DateTimeFormatter does for the
// options, using clock's UTC offset when options names no TimeZone.
func FormatWithClock(t float64, tags []string, options *DateOptions, clock ClockProvider) (string, error) {
	// Resolve the zone, then project the clipped instant into it.
	tag, err := LocaleOf(tags)
	if err != nil || tag == "" {
		tag = "en-US"
	}
	offset, zoneName, err := resolveZone(options.TimeZone, t, clock)
	if err != nil {
		return "", err
	}
	if math.IsNaN(t) || math.IsInf(t, 0) {
		return "Invalid Date", nil
	}
	in := cldr.DateTimeFromEpochMillis(timeClipMs(t) + int64(offset)*1000)
	if s, ok := formatTwoDigitYearAlone(options, tag, in); ok {
		return s, nil
	}

	// Build the field set, then the formatter, falling back to plain en-US
	// when the locale's data cannot build one.
	b, zone := fieldSet(options, cldr.CalendarISO.FromRataDie(in.RataDie).ExtendedYear)
	f, err := cldr.NewDateTimeFormatter(tag, preferences(options), b)
	if errors.Is(err, cldr.ErrDatetimeData) {
		f, err = cldr.NewDateTimeFormatter("en-US", cldr.DateTimePrefs{}, b)
	}
	if err != nil {
		return "Invalid Date", nil
	}
	out := f.Format(in)
	if zone != 0 {
		// TODO(phase 3): format zones with ICU4X's zone data and glue.
		out += " " + formatZone(offset, zoneName, zone)
	}
	return strings.ReplaceAll(out, "\u202f", " "), nil
}

// preferences are the formatter preferences the options override: the
// calendar and the hour cycle, hour12 winning over hourCycle.
func preferences(o *DateOptions) cldr.DateTimePrefs {
	var p cldr.DateTimePrefs
	if o.Calendar != nil {
		p.Calendar, _ = CalendarAlgorithm(*o.Calendar)
	}
	switch {
	case o.Hour12 != nil && *o.Hour12:
		p.HourCycle = cldr.HourCycleClock12
	case o.Hour12 != nil:
		p.HourCycle = cldr.HourCycleClock24
	case o.HourCycle == HourCycleH11:
		p.HourCycle = cldr.HourCycleH11
	case o.HourCycle == HourCycleH12:
		p.HourCycle = cldr.HourCycleH12
	case o.HourCycle == HourCycleH23, o.HourCycle == HourCycleH24:
		// ICU4X has no h24; its closest 24-hour cycle is h23.
		p.HourCycle = cldr.HourCycleH23
	}
	return p
}

// cldrDateFields maps DateFields to the formatter's field sets.
var cldrDateFields = [...]cldr.DateFields{
	DateFieldsNone: cldr.DateNone,
	DateFieldsY:    cldr.DateY,
	DateFieldsM:    cldr.DateM,
	DateFieldsYM:   cldr.DateYM,
	DateFieldsD:    cldr.DateD,
	DateFieldsMD:   cldr.DateMD,
	DateFieldsYMD:  cldr.DateYMD,
	DateFieldsE:    cldr.DateE,
	DateFieldsDE:   cldr.DateDE,
	DateFieldsMDE:  cldr.DateMDE,
	DateFieldsYMDE: cldr.DateYMDE,
}

// fieldSet is the formatter's field set for the options and the zone name
// style to append, isoYear picking the numeric year style.
func fieldSet(o *DateOptions, isoYear int64) (cldr.FieldSetBuilder, TimeZoneName) {
	// Styles have their own field sets.
	if o.DateStyle != 0 || o.TimeStyle != 0 {
		return styleFieldSet(o)
	}

	// The length follows the longest name requested.
	var b cldr.FieldSetBuilder
	df := SelectDateFields(o.Era != 0, o.Year != 0, o.Month != 0, o.Day != 0, o.Weekday != 0)
	switch {
	case o.Month == MonthLong || o.Weekday == WidthLong || o.DayPeriod == WidthLong:
		b.Length = cldr.LengthLong
	case o.Month == MonthShort || o.Month == MonthNarrow || o.Weekday != 0 || o.DayPeriod != 0:
		b.Length = cldr.LengthMedium
	case o.Month != 0:
		b.Length = cldr.LengthShort
	}

	// Two-digit fields align in columns.
	if o.Month == MonthTwoDigit || o.Day == DigitsTwoDigit || o.Hour == DigitsTwoDigit {
		b.Alignment = cldr.AlignmentColumn
	}

	// The year style follows the era and year options.
	switch {
	case o.Era != 0:
		b.YearStyle = cldr.YearStyleWithEra
	case o.Year == DigitsNumeric && isoYear >= 1000:
		// ICU4X's Full shows an era under year 1000 and NoEra shortens the
		// present century; the reference shows neither.
		b.YearStyle = cldr.YearStyleFull
	case o.Year == DigitsNumeric:
		b.YearStyle = cldr.YearStyleNoEra
	case o.Year == DigitsTwoDigit:
		b.YearStyle = cldr.YearStyleAuto
	}

	// The time precision is the smallest unit requested.
	switch {
	case o.FractionalSecondDigits != 0:
		b.Time = cldr.TimeSubsecond + cldr.TimePrecision(min(o.FractionalSecondDigits, 3))
	case o.Second != 0:
		b.Time = cldr.TimeSecond
	case o.Minute != 0:
		b.Time = cldr.TimeMinute
	case o.Hour != 0 || o.DayPeriod != 0:
		b.Time = cldr.TimeHour
	}

	// ICU4X cannot combine a year, month or year-month with a time or zone;
	// widen it to year, month and day as the reference's field bag does.
	if df.IsCalendarPeriod() && (b.Time != cldr.TimeNone || o.TimeZoneName != 0) {
		df = DateFieldsYMD
	}
	b.Date = cldrDateFields[df]
	return b, o.TimeZoneName
}

// styleFieldSet is the field set of dateStyle and timeStyle.
func styleFieldSet(o *DateOptions) (cldr.FieldSetBuilder, TimeZoneName) {
	// The date style picks the date fields, length and year style.
	var b cldr.FieldSetBuilder
	switch o.DateStyle {
	case StyleFull:
		b.Length, b.Date, b.YearStyle = cldr.LengthLong, cldr.DateYMDE, cldr.YearStyleFull
	case StyleLong:
		b.Length, b.Date, b.YearStyle = cldr.LengthLong, cldr.DateYMD, cldr.YearStyleFull
	case StyleMedium:
		b.Length, b.Date, b.YearStyle = cldr.LengthMedium, cldr.DateYMD, cldr.YearStyleFull
	case StyleShort:
		b.Length, b.Date, b.YearStyle = cldr.LengthShort, cldr.DateYMD, cldr.YearStyleAuto
	}

	// The time style picks the precision and zone name.
	var zone TimeZoneName
	switch o.TimeStyle {
	case StyleFull:
		b.Time, zone = cldr.TimeSecond, TZLong
	case StyleLong:
		b.Time, zone = cldr.TimeSecond, TZShort
	case StyleMedium:
		b.Time = cldr.TimeSecond
	case StyleShort:
		b.Time = cldr.TimeMinute
	}
	return b, zone
}

// resolveZone returns the UTC offset in seconds at t and the zone's name:
// the timeZone option's, else clock's, else the host's.
func resolveZone(tzName *string, t float64, clock ClockProvider) (int, string, error) {
	// The instant in whole seconds, clamped as psychoscript does.
	secs := int64(math.Max(-maxEpochSecs, math.Min(maxEpochSecs, math.Floor(t/1000.0))))
	if math.IsNaN(t) {
		secs = 0
	}
	if tzName != nil {
		loc, err := parseTimeZone(*tzName)
		if err != nil {
			return 0, "", fmt.Errorf("invalid time zone: %s", *tzName)
		}
		_, offset := time.Unix(secs, 0).In(loc).Zone()
		return utcOffset(offset), *tzName, nil
	}
	var offset int
	if clock != nil {
		offset = int(math.Round(clock.UTCOffsetMs(t) / 1000.0))
	} else {
		_, offset = time.Unix(secs, 0).In(time.Local).Zone()
	}
	if offset = utcOffset(offset); offset == 0 {
		return 0, "UTC", nil
	}
	return offset, "", nil
}

// utcOffset is an offset as ICU4X's UtcOffset holds it: zero when it is
// beyond 18 hours, as UtcOffset::try_from_seconds rejects it.
func utcOffset(secs int) int {
	if secs > 18*3600 || secs < -18*3600 {
		return 0
	}
	return secs
}

func timeClipMs(t float64) int64 {
	if math.IsNaN(t) || math.IsInf(t, 0) || math.Abs(t) > maxTimeClipMs {
		return 0
	}
	return int64(math.Trunc(t))
}

// formatTwoDigitYearAlone formats { year: "2-digit" } on its own. The
// reference always prints two digits but ICU4X's field sets print the year
// alone in full, so this writes the "yy" pattern in the Gregorian calendar
// with the locale's digits, for the Gregorian and ISO calendars.
func formatTwoDigitYearAlone(o *DateOptions, tag string, in cldr.DateTimeInput) (string, bool) {
	// Only the year alone takes this path.
	if o.Kind == KindTime || o.Year != DigitsTwoDigit ||
		o.Era != 0 || o.Month != 0 || o.Day != 0 || o.Weekday != 0 ||
		o.DayPeriod != 0 || o.Hour != 0 || o.Minute != 0 || o.Second != 0 ||
		o.FractionalSecondDigits != 0 || o.TimeZoneName != 0 ||
		o.DateStyle != 0 || o.TimeStyle != 0 {
		return "", false
	}
	prefs := cldr.ParseCalendarPrefs(tag)
	if o.Calendar != nil {
		if a, ok := CalendarAlgorithm(*o.Calendar); ok {
			prefs.Algorithm = a
		}
	}
	if c := prefs.Resolve(); c != cldr.CalendarGregorian && c != cldr.CalendarISO {
		return "", false
	}
	l, nu := cldr.ParseLocale(tag)
	_, digits := cldr.Decimal(l, nu)
	y := cldr.CalendarGregorian.FromRataDie(in.RataDie).Year % 100
	return string([]rune{digits[y/10], digits[y%10]}), true
}

// formatZone writes a zone name for an offset in seconds as the en-US
// reference does.
func formatZone(offset int, zoneName string, kind TimeZoneName) string {
	switch kind {
	case TZShortOffset:
		return formatOffsetShort(offset)
	case TZLongOffset:
		return formatOffsetLong(offset)
	case TZLong, TZLongGeneric:
		if zoneName == "UTC" {
			return "Coordinated Universal Time"
		}
	case TZShort, TZShortGeneric:
		if zoneName == "UTC" {
			return "UTC"
		}
	}
	return formatOffsetShort(offset)
}

func formatOffsetShort(offsetSecs int) string {
	// Render compact GMT offset without leading hour zero or zero minutes.
	sign := "+"
	if offsetSecs < 0 {
		sign = "-"
		offsetSecs = -offsetSecs
	}
	h := offsetSecs / 3600
	m := (offsetSecs % 3600) / 60
	if m == 0 {
		return fmt.Sprintf("GMT%s%d", sign, h)
	}
	return fmt.Sprintf("GMT%s%d:%02d", sign, h, m)
}

func formatOffsetLong(offsetSecs int) string {
	// Render padded GMT±HH:MM offset.
	sign := "+"
	if offsetSecs < 0 {
		sign = "-"
		offsetSecs = -offsetSecs
	}
	h := offsetSecs / 3600
	m := (offsetSecs % 3600) / 60
	return fmt.Sprintf("GMT%s%02d:%02d", sign, h, m)
}
