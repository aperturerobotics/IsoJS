package cldr

// Calendar is a calendar system ICU4X 2.4 converts dates to, as its
// AnyCalendarKind names them.
type Calendar uint8

// The calendars, named by their BCP 47 "-u-ca-" values.
const (
	// CalendarGregorian the proleptic Gregorian calendar with CE and BCE eras.
	CalendarGregorian Calendar = iota
	// CalendarBuddhist the Thai Buddhist calendar, Gregorian with years from 543 BCE.
	CalendarBuddhist
	// CalendarChinese the Chinese lunisolar calendar.
	CalendarChinese
	// CalendarCoptic the Coptic calendar.
	CalendarCoptic
	// CalendarDangi the Korean lunisolar calendar.
	CalendarDangi
	// CalendarEthiopic the Ethiopian calendar in the Amete Mihret era.
	CalendarEthiopic
	// CalendarEthioaa the Ethiopian calendar in the Amete Alem era.
	CalendarEthioaa
	// CalendarHebrew the Hebrew calendar.
	CalendarHebrew
	// CalendarIndian the Indian national calendar.
	CalendarIndian
	// CalendarHijriCivil the tabular Hijri calendar from the Friday epoch.
	CalendarHijriCivil
	// CalendarHijriTbla the tabular Hijri calendar from the Thursday epoch.
	CalendarHijriTbla
	// CalendarHijriUmmAlQura the Umm al-Qura Hijri calendar.
	CalendarHijriUmmAlQura
	// CalendarISO the ISO 8601 calendar.
	CalendarISO
	// CalendarJapanese the Japanese calendar, Gregorian with imperial eras.
	CalendarJapanese
	// CalendarPersian the Persian solar calendar.
	CalendarPersian
	// CalendarROC the Republic of China calendar, Gregorian with years from 1912.
	CalendarROC
)

// calendarNames are the calendars' BCP 47 names, indexed by Calendar.
var calendarNames = [...]string{
	"gregory", "buddhist", "chinese", "coptic", "dangi", "ethiopic", "ethioaa", "hebrew", "indian",
	"islamic-civil", "islamic-tbla", "islamic-umalqura", "iso8601", "japanese", "persian", "roc",
}

// String returns c's BCP 47 name.
func (c Calendar) String() string {
	return calendarNames[c]
}

// CalendarByName returns the calendar a BCP 47 calendar name other than
// "islamic" and "islamic-rgsa" selects, reporting whether it names one.
func CalendarByName(name string) (Calendar, bool) {
	for i, n := range calendarNames {
		if n == name {
			return Calendar(i), true
		}
	}
	return 0, false
}

// YearAmbiguity is how much of an era year a formatted date needs to be
// read unambiguously, ICU4X's YearAmbiguity.
type YearAmbiguity uint8

// The ambiguities, from least to most needed.
const (
	// YearUnambiguous needs neither era nor century.
	YearUnambiguous YearAmbiguity = iota
	// YearCenturyRequired needs the full year.
	YearCenturyRequired
	// YearEraRequired needs the era.
	YearEraRequired
	// YearEraAndCenturyRequired needs the era and the full year.
	YearEraAndCenturyRequired
)

// LeapStatus is a month's relation to a leap month, ICU4X's LeapStatus.
type LeapStatus uint8

// The leap statuses: an ordinary month, a leap month, and the month a leap
// month follows or repeats.
const (
	// LeapNormal is a month without a leap month of its number.
	LeapNormal LeapStatus = iota
	// LeapLeap is a leap month.
	LeapLeap
	// LeapBase is the month a leap month shares its number with.
	LeapBase
)

// CalendarDate is a day's fields in a calendar, as ICU4X's Date reports them.
// A cyclic year (the Chinese and Korean calendars) has Year in 1 to 60 and
// RelatedISO, the ISO year it mostly overlaps; an era year has Era, EraIndex,
// Year in the era, ExtendedYear and Ambiguity.
type CalendarDate struct {
	// Cyclic reports a cyclic year rather than an era year.
	Cyclic bool
	// Era is the era code, such as "ce" or "reiwa".
	Era string
	// EraIndex is the era's index in the calendar's era list.
	EraIndex int
	// Year is the year in the era or the sexagenary cycle.
	Year int64
	// ExtendedYear is the year counted from the calendar's epoch.
	ExtendedYear int64
	// RelatedISO is a cyclic year's related ISO year.
	RelatedISO int64
	// Ambiguity is the era year's ambiguity.
	Ambiguity YearAmbiguity
	// Ordinal is the month's position in its year, from 1.
	Ordinal int
	// Month is the month's number, which a leap month shares with its base.
	Month int
	// Leap is the month's leap status.
	Leap LeapStatus
	// Day is the day of the month, from 1.
	Day int
	// DayOfYear is the day of the year, from 1.
	DayOfYear int
	// Weekday is the ISO weekday, Monday 1 to Sunday 7.
	Weekday int
}

// FromRataDie returns the fields of the day rd, a rata die (day 1 is
// 0001-01-01 ISO), in c, as ICU4X's Date::from_rata_die does for days within
// a few hundred thousand years of the epoch.
func (c Calendar) FromRataDie(rd int64) CalendarDate {
	// Convert in the calendar, then add the weekday every calendar shares.
	var d CalendarDate
	switch c {
	case CalendarChinese, CalendarDangi:
		d = eastAsianFromRataDie(c == CalendarDangi, rd)
	case CalendarCoptic, CalendarEthiopic, CalendarEthioaa:
		d = copticFromRataDie(c, rd)
	case CalendarHebrew:
		d = hebrewFromRataDie(rd)
	case CalendarIndian:
		d = indianFromRataDie(rd)
	case CalendarHijriCivil, CalendarHijriTbla, CalendarHijriUmmAlQura:
		d = hijriFromRataDie(c, rd)
	case CalendarPersian:
		d = persianFromRataDie(rd)
	default:
		d = gregorianFamilyFromRataDie(c, rd)
	}
	d.Weekday = int(floorMod(rd, 7))
	if d.Weekday == 0 {
		d.Weekday = 7
	}
	return d
}

// floorDiv divides a by b > 0 rounding toward negative infinity.
func floorDiv(a, b int64) int64 {
	q := a / b
	if a%b < 0 {
		q--
	}
	return q
}

// floorMod is a's remainder after floorDiv(a, b), in [0, b).
func floorMod(a, b int64) int64 {
	return a - floorDiv(a, b)*b
}
