package datelocale

// Options holds the raw primitive option values read from an Intl.DateTimeFormat options object.
type Options struct {
	Calendar               *string
	Hour12                 *bool
	HourCycle              *string
	TimeZone               *string
	Weekday                *string
	Era                    *string
	Year                   *string
	Month                  *string
	Day                    *string
	DayPeriod              *string
	Hour                   *string
	Minute                 *string
	Second                 *string
	FractionalSecondDigits *float64
	TimeZoneName           *string
	DateStyle              *string
	TimeStyle              *string
}
