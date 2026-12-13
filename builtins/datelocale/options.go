package datelocale

// Options holds the raw primitive option values read from an Intl.DateTimeFormat options object.
type Options struct {
	// Calendar is the calendar option.
	Calendar *string
	// Hour12 is the hour12 option.
	Hour12 *bool
	// HourCycle is the hourCycle option.
	HourCycle *string
	// TimeZone is the timeZone option.
	TimeZone *string
	// Weekday is the weekday option.
	Weekday *string
	// Era is the era option.
	Era *string
	// Year is the year option.
	Year *string
	// Month is the month option.
	Month *string
	// Day is the day option.
	Day *string
	// DayPeriod is the dayPeriod option.
	DayPeriod *string
	// Hour is the hour option.
	Hour *string
	// Minute is the minute option.
	Minute *string
	// Second is the second option.
	Second *string
	// FractionalSecondDigits is the fractionalSecondDigits option.
	FractionalSecondDigits *float64
	// TimeZoneName is the timeZoneName option.
	TimeZoneName *string
	// DateStyle is the dateStyle option.
	DateStyle *string
	// TimeStyle is the timeStyle option.
	TimeStyle *string
}
