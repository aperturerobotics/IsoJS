package cldr

import "errors"

// DateFields selects the date fields of a field set, as ICU4X's DateFields
// does; DateNone leaves the date out.
type DateFields uint8

// The date field sets: day, month and day, year month and day, the same with
// the weekday, the weekday alone, and the calendar periods month, year and
// month, and year.
const (
	// DateNone leaves the date out.
	DateNone DateFields = iota
	// DateD is the day.
	DateD
	// DateMD is the month and day.
	DateMD
	// DateYMD is the year, month and day.
	DateYMD
	// DateDE is the day and weekday.
	DateDE
	// DateMDE is the month, day and weekday.
	DateMDE
	// DateYMDE is the year, month, day and weekday.
	DateYMDE
	// DateE is the weekday alone.
	DateE
	// DateM is the month, a calendar period.
	DateM
	// DateYM is the year and month, a calendar period.
	DateYM
	// DateY is the year, a calendar period.
	DateY
)

// Length is a field set's length; LengthNone takes the default, medium.
type Length uint8

// The lengths.
const (
	// LengthNone takes the default length, medium.
	LengthNone Length = iota
	// LengthLong spells names out.
	LengthLong
	// LengthMedium abbreviates names.
	LengthMedium
	// LengthShort writes numbers.
	LengthShort
)

// Alignment is a field set's alignment; Column pads one-digit numbers.
type Alignment uint8

// The alignments.
const (
	// AlignmentNone takes the default alignment.
	AlignmentNone Alignment = iota
	// AlignmentAuto writes numbers at their natural width.
	AlignmentAuto
	// AlignmentColumn pads one-digit numbers for columns.
	AlignmentColumn
)

// YearStyle chooses how much of the year and era a date shows.
type YearStyle uint8

// The year styles.
const (
	// YearStyleNone takes the default year style.
	YearStyleNone YearStyle = iota
	// YearStyleAuto shortens the year and era when unambiguous.
	YearStyleAuto
	// YearStyleFull shows the full year and the era when needed.
	YearStyleFull
	// YearStyleWithEra always shows the era.
	YearStyleWithEra
	// YearStyleNoEra never shows the era.
	YearStyleNoEra
)

// TimePrecision is the smallest time unit shown; TimeNone leaves the time
// out. TimeSubsecond plus n, for n from 1 to 9, shows n fraction digits.
type TimePrecision uint8

// The time precisions.
const (
	// TimeNone leaves the time out.
	TimeNone TimePrecision = iota
	// TimeHour shows hours.
	TimeHour
	// TimeMinute shows minutes.
	TimeMinute
	// TimeSecond shows seconds.
	TimeSecond
	// TimeSubsecond plus n shows n fraction digits.
	TimeSubsecond
)

// HourCycle is the hour cycle preference, ICU4X's HourCycle.
type HourCycle uint8

// The hour cycles: 0 to 11, 1 to 12, 0 to 23, and the locale's 12 or 24
// hour clock.
const (
	// HourCycleNone keeps the locale's hour cycle.
	HourCycleNone HourCycle = iota
	// HourCycleH11 counts 0 to 11.
	HourCycleH11
	// HourCycleH12 counts 1 to 12.
	HourCycleH12
	// HourCycleH23 counts 0 to 23.
	HourCycleH23
	// HourCycleClock12 uses the locale's 12 hour clock.
	HourCycleClock12
	// HourCycleClock24 uses the locale's 24 hour clock.
	HourCycleClock24
)

// FieldSetBuilder is ICU4X's FieldSetBuilder.
type FieldSetBuilder struct {
	// Date is the date fields.
	Date DateFields
	// Length is the names' length.
	Length Length
	// Alignment is the numbers' alignment.
	Alignment Alignment
	// YearStyle is the year and era style.
	YearStyle YearStyle
	// Time is the time precision.
	Time TimePrecision
	// Zone is the zone style.
	Zone ZoneStyle
}

// The builder errors, ICU4X's BuilderError.
var (
	// ErrMissingDateFields reports a field set with no date or time.
	ErrMissingDateFields = errors.New("cldr: field set has no date or time fields")
	// ErrInvalidDateFields reports a calendar period combined with a time or
	// zone.
	ErrInvalidDateFields = errors.New("cldr: date fields do not combine with a time")
	// ErrSuperfluousOptions reports options the fields do not take.
	ErrSuperfluousOptions = errors.New("cldr: field set has options its fields do not take")
	// ErrUnsupportedDatetime reports a pattern field the port does not write.
	ErrUnsupportedDatetime = errors.New("cldr: datetime pattern has an unsupported field")
	// ErrDatetimeData reports data missing for the locale.
	ErrDatetimeData = errors.New("cldr: datetime data not found")
)

// dtRaw is a built field set: its parts and the options they took.
type dtRaw struct {
	date      DateFields
	time      bool
	length    Length
	alignment Alignment
	yearStyle YearStyle
	precision TimePrecision
	zone      ZoneStyle
}

// build checks b as build_composite does: a zone alone takes no options,
// and a date with a zone takes the options a date alone takes.
func (b FieldSetBuilder) build() (dtRaw, error) {
	// Split the field set into its parts.
	r := dtRaw{date: b.Date, time: b.Time != TimeNone, zone: b.Zone}

	// Reject field sets ICU4X cannot build.
	period := b.Date == DateM || b.Date == DateYM || b.Date == DateY
	switch {
	case b.Date == DateNone && b.Time == TimeNone && b.Zone == ZoneNone:
		return r, ErrMissingDateFields
	case (b.Time != TimeNone || b.Zone != ZoneNone) && period:
		return r, ErrInvalidDateFields
	}

	// Take the options the date and time use.
	if b.Date != DateNone || r.time {
		r.length, b.Length = b.Length, LengthNone
	}
	if r.time || b.Date != DateNone && b.Date != DateE {
		r.alignment, b.Alignment = b.Alignment, AlignmentNone
	}
	withYear := b.Date == DateYMD || b.Date == DateYMDE
	if !r.time {
		withYear = withYear || b.Date == DateY || b.Date == DateYM
	}
	if withYear {
		r.yearStyle, b.YearStyle = b.YearStyle, YearStyleNone
	}
	r.precision, b.Time = b.Time, TimeNone
	b.Date, b.Zone = DateNone, ZoneNone

	// Any option left over is superfluous.
	if b != (FieldSetBuilder{}) {
		return r, ErrSuperfluousOptions
	}
	return r, nil
}

// dtDateAttrs are the date pattern attributes by date fields.
var dtDateAttrs = [...]string{
	DateD: "d", DateMD: "m0d", DateYMD: "ym0d", DateDE: "de", DateMDE: "m0de", DateYMDE: "ym0de",
	DateE: "e", DateM: "m0", DateYM: "ym0", DateY: "y",
}

// dtGlueLengths are the glue attributes' length prefixes; the glue type
// follows: "dt", "dz", "tz" or "dtz".
var dtGlueLengths = [...]string{LengthLong: "l", LengthMedium: "m", LengthShort: "s"}
