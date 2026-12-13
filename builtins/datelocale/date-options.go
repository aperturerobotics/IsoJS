package datelocale

// DateOptions holds the validated, resolved options ready for formatting.
type DateOptions struct {
	Kind                   DateKind
	Calendar               *string
	Hour12                 *bool
	HourCycle              HourCycle
	TimeZone               *string
	Weekday                Width
	Era                    Width
	Year                   Digits
	Month                  Month
	Day                    Digits
	DayPeriod              Width
	Hour                   Digits
	Minute                 Digits
	Second                 Digits
	FractionalSecondDigits uint8
	TimeZoneName           TimeZoneName
	DateStyle              Style
	TimeStyle              Style
}
