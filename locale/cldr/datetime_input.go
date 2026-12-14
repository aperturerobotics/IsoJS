package cldr

// DateTimeInput is a local date and time: a rata die (day 1 is 0001-01-01
// ISO) and the time of day.
type DateTimeInput struct {
	// RataDie is the date's day number.
	RataDie int64
	// Hour is the hour from 0 to 23.
	Hour int
	// Minute is the minute from 0 to 59.
	Minute int
	// Second is the second from 0 to 59.
	Second int
	// Nanosecond is the fraction of the second.
	Nanosecond int
	// Zone is the zone a formatter with a zone style names.
	Zone TimeZoneInfo
}

// DateTimeFromEpochMillis splits ms since the Unix epoch into a date and
// time of day in UTC.
func DateTimeFromEpochMillis(ms int64) DateTimeInput {
	// Split off the day, then the time of day's units.
	const day = 86_400_000
	d := floorDiv(ms, day)
	tod := ms - d*day
	return DateTimeInput{
		RataDie:    d + 719_163,
		Hour:       int(tod / 3_600_000),
		Minute:     int(tod / 60_000 % 60),
		Second:     int(tod / 1000 % 60),
		Nanosecond: int(tod%1000) * 1_000_000,
	}
}
