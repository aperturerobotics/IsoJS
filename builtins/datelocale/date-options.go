package datelocale

// DateOptions holds the validated, resolved options ready for formatting.
type DateOptions struct {
	// Kind says which toLocale method was called.
	Kind DateKind
	// Calendar is the calendar name, nil when it was not given.
	Calendar *string
	// Hour12 is the hour12 option, nil when it was not given.
	Hour12 *bool
	// HourCycle is the resolved hour cycle, zero when it was not given.
	HourCycle HourCycle
	// TimeZone is the time zone name, nil when it was not given.
	TimeZone *string
	// Weekday is the weekday width, zero when it is not shown.
	Weekday Width
	// Era is the era width, zero when it is not shown.
	Era Width
	// Year is the year digits, zero when it is not shown.
	Year Digits
	// Month is the month form, zero when it is not shown.
	Month Month
	// Day is the day digits, zero when it is not shown.
	Day Digits
	// DayPeriod is the day period width, zero when it is not shown.
	DayPeriod Width
	// Hour is the hour digits, zero when it is not shown.
	Hour Digits
	// Minute is the minute digits, zero when it is not shown.
	Minute Digits
	// Second is the second digits, zero when it is not shown.
	Second Digits
	// FractionalSecondDigits is the number of fractional-second digits, zero when
	// none are shown.
	FractionalSecondDigits uint8
	// TimeZoneName is the time zone name format, zero when it is not shown.
	TimeZoneName TimeZoneName
	// DateStyle is the date style preset, zero when it is not set.
	DateStyle Style
	// TimeStyle is the time style preset, zero when it is not set.
	TimeStyle Style
}
