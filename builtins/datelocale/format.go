package datelocale

import (
	"fmt"
	"math"
	"strings"
	"time"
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

// FormatWithClock formats instant t using clock's UTC offset when options does
// not specify an explicit TimeZone.
func FormatWithClock(t float64, tags []string, options *DateOptions, clock ClockProvider) (string, error) {
	// Return "Invalid Date" for non-finite timestamps.
	if math.IsNaN(t) || math.IsInf(t, 0) {
		return "Invalid Date", nil
	}

	// Resolve time zone and project the clipped timestamp into that zone.
	loc, zoneName, err := resolveLocation(options.TimeZone, t, clock)
	if err != nil {
		return "", err
	}
	ms := timeClipMs(t)
	inst := time.UnixMilli(ms).In(loc)

	// Handle the standalone 2-digit Gregorian/ISO8601 year fast path.
	if s, ok := formatTwoDigitYearAlone(options, inst); ok {
		return s, nil
	}

	// Format either style presets or explicit component fields.
	locale, _ := LocaleOf(tags)
	var out string
	if options.DateStyle != 0 || options.TimeStyle != 0 {
		out = formatStyled(inst, locale, zoneName, options)
	} else {
		out = formatComponents(inst, locale, zoneName, options)
	}
	return strings.ReplaceAll(out, " ", " "), nil
}

func resolveLocation(tzName *string, t float64, clock ClockProvider) (*time.Location, string, error) {
	// Explicit timeZone option takes precedence.
	if tzName != nil {
		loc, err := parseTimeZone(*tzName)
		if err != nil {
			return nil, "", fmt.Errorf("invalid time zone: %s", *tzName)
		}
		return loc, *tzName, nil
	}

	// Fall back to the run clock's UTC offset when supplied.
	if clock != nil {
		offsetMs := clock.UTCOffsetMs(t)
		offsetSecs := int(math.Round(offsetMs / 1000.0))
		if offsetSecs == 0 {
			return time.UTC, "UTC", nil
		}
		name := formatOffsetShort(offsetSecs)
		return time.FixedZone(name, offsetSecs), name, nil
	}

	// Otherwise use the host's local zone, naming zero-offset UTC explicitly.
	secs := int64(math.Max(-maxEpochSecs, math.Min(maxEpochSecs, math.Floor(t/1000.0))))
	localInst := time.Unix(secs, 0).In(time.Local)
	name, offset := localInst.Zone()
	if offset == 0 {
		return time.UTC, "UTC", nil
	}
	return time.Local, name, nil
}

func timeClipMs(t float64) int64 {
	if math.IsNaN(t) || math.IsInf(t, 0) || math.Abs(t) > maxTimeClipMs {
		return 0
	}
	return int64(math.Trunc(t))
}

func formatTwoDigitYearAlone(o *DateOptions, inst time.Time) (string, bool) {
	// Match standalone { year: "2-digit" } with no other date/time/style options.
	if o.Kind == KindTime || o.Year != DigitsTwoDigit ||
		o.Era != 0 || o.Month != 0 || o.Day != 0 || o.Weekday != 0 ||
		o.DayPeriod != 0 || o.Hour != 0 || o.Minute != 0 || o.Second != 0 ||
		o.FractionalSecondDigits != 0 || o.TimeZoneName != 0 ||
		o.DateStyle != 0 || o.TimeStyle != 0 {
		return "", false
	}

	// Restrict to Gregorian or ISO 8601 calendars (the default when unset).
	if o.Calendar != nil {
		cal, ok := CalendarAlgorithm(*o.Calendar)
		if ok && cal != "gregory" && cal != "iso8601" {
			return "", false
		}
	}
	y := inst.Year() % 100
	if y < 0 {
		y = -y
	}
	return fmt.Sprintf("%02d", y), true
}

func formatStyled(inst time.Time, locale, zoneName string, o *DateOptions) string {
	// Format dateStyle and timeStyle parts independently, then join.
	var parts []string
	if o.DateStyle != 0 {
		parts = append(parts, formatDateStyle(inst, o.DateStyle))
	}
	if o.TimeStyle != 0 {
		parts = append(parts, formatTimeStyle(inst, zoneName, o))
	}
	if len(parts) == 2 && (o.DateStyle == StyleFull || o.DateStyle == StyleLong) {
		return parts[0] + " at " + parts[1]
	}
	return strings.Join(parts, ", ")
}

func formatDateStyle(inst time.Time, style Style) string {
	switch style {
	case StyleFull:
		return inst.Format("Monday, January 2, 2006")
	case StyleLong:
		return inst.Format("January 2, 2006")
	case StyleMedium:
		return inst.Format("Jan 2, 2006")
	case StyleShort:
		return fmt.Sprintf("%d/%d/%02d", int(inst.Month()), inst.Day(), inst.Year()%100)
	default:
		return ""
	}
}

func formatTimeStyle(inst time.Time, zoneName string, o *DateOptions) string {
	// Derive time precision and zone suffix from timeStyle.
	withSec := o.TimeStyle != StyleShort
	timeStr := formatTimeValue(inst, DigitsNumeric, DigitsNumeric, boolDigits(withSec), 0, o)
	switch o.TimeStyle {
	case StyleFull:
		return timeStr + " " + formatZone(inst, zoneName, TZLong)
	case StyleLong:
		return timeStr + " " + formatZone(inst, zoneName, TZShort)
	default:
		return timeStr
	}
}

func formatComponents(inst time.Time, locale, zoneName string, o *DateOptions) string {
	// Determine date field set and widen calendar-period sets when combined with time/zone.
	df := SelectDateFields(o.Era != 0, o.Year != 0, o.Month != 0, o.Day != 0, o.Weekday != 0)
	hasTime := o.Hour != 0 || o.Minute != 0 || o.Second != 0 || o.FractionalSecondDigits != 0 || o.DayPeriod != 0
	if df.IsCalendarPeriod() && (hasTime || o.TimeZoneName != 0) {
		df = DateFieldsYMD
	}

	// Assemble date, time, and time-zone segments.
	var parts []string
	if df != DateFieldsNone {
		parts = append(parts, formatDatePart(inst, df, o))
	}
	if hasTime {
		parts = append(parts, formatTimeValue(inst, o.Hour, o.Minute, o.Second, o.FractionalSecondDigits, o))
	}
	out := strings.Join(parts, ", ")
	if o.TimeZoneName != 0 {
		z := formatZone(inst, zoneName, o.TimeZoneName)
		if out != "" {
			out += " " + z
		} else {
			out = z
		}
	}
	return out
}

func formatDatePart(inst time.Time, df DateFields, o *DateOptions) string {
	// Format numeric slash dates when month is numeric/2-digit and no weekday/era is shown.
	isNumericMonth := o.Month == MonthNumeric || o.Month == MonthTwoDigit || o.Month == 0
	if df == DateFieldsYMD && isNumericMonth && o.Era == 0 {
		m := formatMonthValue(inst, defaultMonth(o.Month))
		d := formatDayValue(inst, defaultDigits(o.Day))
		y := formatYearValue(inst, defaultDigits(o.Year))
		return m + "/" + d + "/" + y
	}

	// Build textual date representation for all other combinations.
	var segs []string
	if o.Weekday != 0 {
		segs = append(segs, formatWeekdayValue(inst, o.Weekday))
	}
	var md []string
	if df == DateFieldsM || df == DateFieldsYM || df == DateFieldsMD || df == DateFieldsYMD || df == DateFieldsMDE || df == DateFieldsYMDE {
		md = append(md, formatMonthValue(inst, defaultMonth(o.Month)))
	}
	if df == DateFieldsD || df == DateFieldsMD || df == DateFieldsYMD || df == DateFieldsDE || df == DateFieldsMDE || df == DateFieldsYMDE {
		md = append(md, formatDayValue(inst, defaultDigits(o.Day)))
	}
	if len(md) > 0 {
		segs = append(segs, strings.Join(md, " "))
	}

	// Append year and optional era suffix.
	if df == DateFieldsY || df == DateFieldsYM || df == DateFieldsYMD || df == DateFieldsYMDE {
		y := formatYearValue(inst, defaultDigits(o.Year))
		if o.Era != 0 {
			y += " " + formatEraValue(inst, o.Era)
		}
		segs = append(segs, y)
	}
	return strings.Join(segs, ", ")
}

func formatTimeValue(inst time.Time, hour, minute, second Digits, frac uint8, o *DateOptions) string {
	// Resolve effective 12-hour vs 24-hour cycle.
	use12, hc := resolveEffectiveClock(o)
	h24 := inst.Hour()
	var hVal int
	var suffix string

	// Choose AM or PM and the hour value for a 12-hour clock, or the hour value
	// for a 24-hour clock.
	if use12 {
		if h24 < 12 {
			suffix = " AM"
		} else {
			suffix = " PM"
		}
		hVal = h24 % 12
		if hc != HourCycleH11 && hVal == 0 {
			hVal = 12
		}
	} else {
		hVal = h24
		if hc == HourCycleH24 && hVal == 0 {
			hVal = 24
		}
	}

	// Format requested time components (hour, minute, second, fractional seconds).
	var cols []string
	if hour != 0 || o.DayPeriod != 0 {
		if hour == DigitsTwoDigit || (!use12 && hour != 0) {
			cols = append(cols, fmt.Sprintf("%02d", hVal))
		} else {
			cols = append(cols, fmt.Sprintf("%d", hVal))
		}
	}
	if minute != 0 {
		cols = append(cols, fmt.Sprintf("%02d", inst.Minute()))
	}
	if second != 0 || frac != 0 {
		s := fmt.Sprintf("%02d", inst.Second())
		if frac > 0 {
			ms := inst.Nanosecond() / 1_000_000
			fracStr := fmt.Sprintf("%03d", ms)
			s += "." + fracStr[:frac]
		}
		cols = append(cols, s)
	}
	return strings.Join(cols, ":") + suffix
}

func resolveEffectiveClock(o *DateOptions) (bool, HourCycle) {
	if o.Hour12 != nil {
		if *o.Hour12 {
			return true, HourCycleH12
		}
		return false, HourCycleH23
	}
	switch o.HourCycle {
	case HourCycleH11:
		return true, HourCycleH11
	case HourCycleH12:
		return true, HourCycleH12
	case HourCycleH23:
		return false, HourCycleH23
	case HourCycleH24:
		return false, HourCycleH24
	default:
		return true, HourCycleH12
	}
}

func formatWeekdayValue(inst time.Time, w Width) string {
	switch w {
	case WidthNarrow:
		return inst.Weekday().String()[:1]
	case WidthShort:
		return inst.Format("Mon")
	default:
		return inst.Format("Monday")
	}
}

func formatMonthValue(inst time.Time, m Month) string {
	switch m {
	case MonthTwoDigit:
		return fmt.Sprintf("%02d", int(inst.Month()))
	case MonthNumeric:
		return fmt.Sprintf("%d", int(inst.Month()))
	case MonthNarrow:
		return inst.Month().String()[:1]
	case MonthShort:
		return inst.Format("Jan")
	case MonthLong:
		return inst.Format("January")
	default:
		return fmt.Sprintf("%d", int(inst.Month()))
	}
}

func formatDayValue(inst time.Time, d Digits) string {
	if d == DigitsTwoDigit {
		return fmt.Sprintf("%02d", inst.Day())
	}
	return fmt.Sprintf("%d", inst.Day())
}

func formatYearValue(inst time.Time, y Digits) string {
	// Convert astronomical year <= 0 to positive BC year and format to requested width.
	yr := inst.Year()
	if yr <= 0 {
		yr = 1 - yr
	}
	if y == DigitsTwoDigit {
		return fmt.Sprintf("%02d", yr%100)
	}
	return fmt.Sprintf("%d", yr)
}

func formatEraValue(inst time.Time, w Width) string {
	ad := inst.Year() > 0
	switch w {
	case WidthNarrow:
		if ad {
			return "A"
		}
		return "B"
	case WidthLong:
		if ad {
			return "Anno Domini"
		}
		return "Before Christ"
	default:
		if ad {
			return "AD"
		}
		return "BC"
	}
}

func formatZone(inst time.Time, zoneName string, kind TimeZoneName) string {
	abbr, offset := inst.Zone()
	switch kind {
	case TZShortOffset:
		return formatOffsetShort(offset)
	case TZLongOffset:
		return formatOffsetLong(offset)
	case TZLong, TZLongGeneric:
		if zoneName != "" {
			return zoneName
		}
		return abbr
	default:
		if abbr != "" {
			return abbr
		}
		return formatOffsetShort(offset)
	}
}

func formatOffsetShort(offsetSecs int) string {
	// Render compact GMT offset without leading hour zero or zero minutes.
	if offsetSecs == 0 {
		return "GMT"
	}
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
	if offsetSecs == 0 {
		return "GMT"
	}
	sign := "+"
	if offsetSecs < 0 {
		sign = "-"
		offsetSecs = -offsetSecs
	}
	h := offsetSecs / 3600
	m := (offsetSecs % 3600) / 60
	return fmt.Sprintf("GMT%s%02d:%02d", sign, h, m)
}

func defaultMonth(m Month) Month {
	if m == 0 {
		return MonthNumeric
	}
	return m
}

func defaultDigits(d Digits) Digits {
	if d == 0 {
		return DigitsNumeric
	}
	return d
}

func boolDigits(on bool) Digits {
	if on {
		return DigitsNumeric
	}
	return 0
}
