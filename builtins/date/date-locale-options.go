package date

// DateLocaleOptions holds the string/boolean/numeric options resolved for Intl.DateTimeFormat.
type DateLocaleOptions struct {
	// Calendar is the calendar option, nil when it was not given.
	Calendar *string
	// Hour12 is the hour12 option, nil when it was not given.
	Hour12 *bool
	// HourCycle is the hourCycle option, nil when it was not given.
	HourCycle *string
	// TimeZone is the timeZone option, nil when it was not given.
	TimeZone *string
	// Weekday is the weekday option, nil when it was not given.
	Weekday *string
	// Era is the era option, nil when it was not given.
	Era *string
	// Year is the year option, nil when it was not given.
	Year *string
	// Month is the month option, nil when it was not given.
	Month *string
	// Day is the day option, nil when it was not given.
	Day *string
	// DayPeriod is the dayPeriod option, nil when it was not given.
	DayPeriod *string
	// Hour is the hour option, nil when it was not given.
	Hour *string
	// Minute is the minute option, nil when it was not given.
	Minute *string
	// Second is the second option, nil when it was not given.
	Second *string
	// FractionalSecondDigits is the fractionalSecondDigits option, nil when it was
	// not given.
	FractionalSecondDigits *float64
	// TimeZoneName is the timeZoneName option, nil when it was not given.
	TimeZoneName *string
	// DateStyle is the dateStyle option, nil when it was not given.
	DateStyle *string
	// TimeStyle is the timeStyle option, nil when it was not given.
	TimeStyle *string
}
