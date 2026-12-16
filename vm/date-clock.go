package vm

// DateClock is a run's clock, psychoscript's ClockProvider: the current time
// Date reads, and the local zone's UTC offset in milliseconds east of UTC and
// its designation, such as "UTC" or "PST", at an instant. It must answer the
// same for the same instant, as local to UTC conversion asks it twice.
type DateClock interface {
	// NowMS is the current time in milliseconds since the epoch, or an error
	// the program's Date call throws as an Error with its text.
	NowMS() (float64, error)
	// UTCOffsetMS is the local zone's offset and designation at utcMS.
	UTCOffsetMS(utcMS float64) (float64, string)
}
