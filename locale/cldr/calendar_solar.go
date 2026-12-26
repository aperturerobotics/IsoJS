package cldr

import "slices"

// The solar calendars, ports of ICU4X 2.4's calendrical_calculations and
// icu_calendar arithmetic. Days are rata dice, day 1 being 0001-01-01 ISO;
// years are proleptic, with year 0 before year 1.

// gregorianLeap reports whether y is a leap year in the Gregorian calendar.
func gregorianLeap(y int64) bool {
	if y%25 != 0 {
		return y%4 == 0
	}
	return y%16 == 0
}

// gregorianDayBeforeYear is the rata die of the day before y-01-01.
func gregorianDayBeforeYear(y int64) int64 {
	p := y - 1
	return 365*p + floorDiv(p, 4) - floorDiv(p, 100) + floorDiv(p, 400)
}

// gregorianDaysBeforeMonth is the number of days of year y before month m.
func gregorianDaysBeforeMonth(y int64, m int) int {
	switch m {
	case 1:
		return 0
	case 2:
		return 31
	}
	leap := 0
	if gregorianLeap(y) {
		leap = 1
	}
	return 59 + leap + (979*m-2919)>>5
}

// fixedFromGregorian is the rata die of y-m-d in the Gregorian calendar.
func fixedFromGregorian(y int64, m, d int) int64 {
	return gregorianDayBeforeYear(y) + int64(gregorianDaysBeforeMonth(y, m)+d)
}

// gregorianYearFromFixed is the Gregorian year of the day rd.
func gregorianYearFromFixed(rd int64) int64 {
	// Count the 400, 100, 4 and 1 year cycles before the day.
	d := rd - 1
	n400 := floorDiv(d, 146097)
	d = floorMod(d, 146097)
	n100, d := d/36524, d%36524
	n4, d := d/1461, d%1461
	n1 := d / 365

	// The year is past those cycles, unless the day ends a leap cycle.
	y := 400*n400 + 100*n100 + 4*n4 + n1
	if n100 != 4 && n1 != 4 {
		y++
	}
	return y
}

// gregorianFromFixed returns the Gregorian year, month, day and day of the
// year of the day rd.
func gregorianFromFixed(rd int64) (y int64, m, d, doy int) {
	// Find the year, then the last month starting before the day: the one
	// months of 31 days would give, or the next.
	y = gregorianYearFromFixed(rd)
	doy = int(rd - gregorianDayBeforeYear(y))
	m = (doy-1)/31 + 1
	if m < 12 && gregorianDaysBeforeMonth(y, m+1) < doy {
		m++
	}
	return y, m, doy - gregorianDaysBeforeMonth(y, m), doy
}

// fixedFromJulian is the rata die of y-m-d in the proleptic Julian
// calendar, with year 0 before year 1.
func fixedFromJulian(y int64, m, d int) int64 {
	// Count the days before the month, then the years before the year.
	leap := int64(0)
	if floorMod(y, 4) == 0 {
		leap = 1
	}
	before := int64(0)
	switch {
	case m == 2:
		before = 31
	case m > 2:
		before = 59 + leap + int64((979*m-2919)>>5)
	}
	return julianEpoch - 1 + 365*(y-1) + floorDiv(y-1, 4) + before + int64(d)
}

// The calendars' epochs, as rata dice of their first days.
var (
	julianEpoch     = fixedFromGregorian(0, 12, 30)
	copticEpoch     = fixedFromJulian(284, 8, 29)
	persianEpoch    = fixedFromJulian(622, 3, 19)
	hijriEpochFri   = fixedFromJulian(622, 7, 16)
	hijriEpochThu   = fixedFromJulian(622, 7, 15)
	hebrewEpoch     = fixedFromJulian(-3760, 10, 7)
	japaneseEraDays = [...]struct {
		y         int64
		m, d      int
		era       string
		eraIndex  int
		yearStart int64
	}{
		{1868, 10, 23, "meiji", 2, 1868},
		{1912, 7, 30, "taisho", 3, 1912},
		{1926, 12, 25, "showa", 4, 1926},
		{1989, 1, 8, "heisei", 5, 1989},
		{2019, 5, 1, "reiwa", 6, 2019},
	}
)

// ceBce is the era year of the Gregorian extended year y.
func ceBce(d *CalendarDate, y int64) {
	// Years from 1 are CE, with the century needed outside 1950 to 2049.
	d.ExtendedYear = y
	if y > 0 {
		d.Era, d.EraIndex, d.Year = "ce", 1, y
		switch {
		case y <= 999:
			d.Ambiguity = YearEraAndCenturyRequired
		case y >= 1950 && y <= 2049:
			d.Ambiguity = YearUnambiguous
		default:
			d.Ambiguity = YearCenturyRequired
		}
		return
	}
	d.Era, d.EraIndex, d.Year, d.Ambiguity = "bce", 0, 1-y, YearEraAndCenturyRequired
}

// gregorianFamilyFromRataDie converts rd to the calendars that count months
// and days as the Gregorian calendar does: Gregorian, ISO, Buddhist, ROC and
// Japanese, which differ only in their eras.
func gregorianFamilyFromRataDie(c Calendar, rd int64) CalendarDate {
	// Convert, then name the year as the calendar does.
	y, m, day, doy := gregorianFromFixed(rd)
	d := CalendarDate{Ordinal: m, Month: m, Day: day, DayOfYear: doy}
	switch c {
	case CalendarISO:
		d.Era, d.Year, d.ExtendedYear = "default", y, y
	case CalendarBuddhist:
		d.Era, d.Year, d.ExtendedYear, d.Ambiguity = "be", y+543, y+543, YearCenturyRequired
	case CalendarROC:
		d.ExtendedYear, d.Ambiguity = y-1911, YearCenturyRequired
		d.Era, d.EraIndex, d.Year = "roc", 1, d.ExtendedYear
		if d.ExtendedYear <= 0 {
			d.Era, d.EraIndex, d.Year, d.Ambiguity = "broc", 0, 1-d.ExtendedYear, YearEraAndCenturyRequired
		}
	case CalendarJapanese:
		japaneseEra(&d, y, m, day)
	default:
		ceBce(&d, y)
	}
	return d
}

// japaneseEra names the year of y-m-d in the Japanese calendar: in the last
// era starting on or before it, from Meiji 6, else in CE or BCE.
func japaneseEra(d *CalendarDate, y int64, m, day int) {
	// Find the era, comparing the date with each era's first day.
	for i := len(japaneseEraDays) - 1; i >= 0; i-- {
		e := japaneseEraDays[i]
		if cmpDate(y, m, day, e.y, e.m, e.d) < 0 {
			continue
		}
		if e.era == "meiji" && y-e.yearStart+1 < 6 {
			break
		}
		d.Era, d.EraIndex, d.Year = e.era, e.eraIndex, y-e.yearStart+1
		d.ExtendedYear, d.Ambiguity = y, YearCenturyRequired
		return
	}
	ceBce(d, y)
}

// cmpDate compares two year, month, day triples.
func cmpDate(y1 int64, m1, d1 int, y2 int64, m2, d2 int) int {
	switch {
	case y1 != y2:
		return cmpInt(y1, y2)
	case m1 != m2:
		return cmpInt(int64(m1), int64(m2))
	}
	return cmpInt(int64(d1), int64(d2))
}

// cmpInt compares two integers.
func cmpInt(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// fixedFromCoptic is the rata die of y-m-d in the Coptic calendar.
func fixedFromCoptic(y int64, m, d int) int64 {
	return copticEpoch - 1 + 365*(y-1) + floorDiv(y, 4) + int64(30*(m-1)+d)
}

// copticFromRataDie converts rd to the Coptic calendar, or the Ethiopian
// one, which counts its months and days and names its years differently.
func copticFromRataDie(c Calendar, rd int64) CalendarDate {
	// Convert to Coptic: twelve 30 day months and five or six epagomenal days.
	y := floorDiv(4*(rd-copticEpoch)+1463, 1461)
	m := int(floorDiv(rd-fixedFromCoptic(y, 1, 1), 30)) + 1
	day := int(rd + 1 - fixedFromCoptic(y, m, 1))
	d := CalendarDate{Ordinal: m, Month: m, Day: day, DayOfYear: 30*(m-1) + day, Ambiguity: YearCenturyRequired}

	// Name the year: Anno Martyrum, or Amete Mihret from its first year and
	// Amete Alem before it.
	switch c {
	case CalendarCoptic:
		d.Era, d.Year, d.ExtendedYear = "am", y, y
	case CalendarEthioaa:
		d.Era, d.Year, d.ExtendedYear = "aa", y+5776, y+5776
	default:
		d.ExtendedYear = y + 276
		d.Era, d.EraIndex, d.Year = "am", 1, y+276
		if d.ExtendedYear <= 0 {
			d.Era, d.EraIndex, d.Year = "aa", 0, y+5776
		}
	}
	return d
}

// indianFromRataDie converts rd to the Indian national calendar, whose year
// starts on the 81st day of the ISO year 78 years later.
func indianFromRataDie(rd int64) CalendarDate {
	// Count the days from the year's start, which may be in the ISO year
	// before.
	iso := gregorianYearFromFixed(rd)
	isoDay := int(rd - gregorianDayBeforeYear(iso))
	y := iso - 78
	doy := isoDay - 80
	if isoDay <= 80 {
		y--
		doy = 365 + isoDay - 80
		if gregorianLeap(y + 78) {
			doy++
		}
	}

	// Walk the months: six of 31 days, the first of 30 outside leap years,
	// then six of 30.
	leap := gregorianLeap(y + 78)
	monthDays := func(m int) int {
		n := 30
		if m <= 6 {
			n++
		}
		if m == 1 && !leap {
			n--
		}
		return n
	}
	m, day := 1, doy
	for m <= 12 && day > monthDays(m) {
		day -= monthDays(m)
		m++
	}
	return CalendarDate{
		Era: "shaka", Year: y, ExtendedYear: y, Ambiguity: YearCenturyRequired,
		Ordinal: m, Month: m, Day: day, DayOfYear: doy,
	}
}

// persianNonLeapCorrection are the years the 33 year rule makes leap that
// are not, each followed by a leap year the rule doesn't make leap.
var persianNonLeapCorrection = []int64{
	1502, 1601, 1634, 1667, 1700, 1733, 1766, 1799, 1832, 1865, 1898, 1931, 1964, 1997, 2030, 2059,
	2063, 2096, 2129, 2158, 2162, 2191, 2195, 2224, 2228, 2257, 2261, 2290, 2294, 2323, 2327, 2356,
	2360, 2389, 2393, 2422, 2426, 2455, 2459, 2488, 2492, 2521, 2525, 2554, 2558, 2587, 2591, 2620,
	2624, 2653, 2657, 2686, 2690, 2719, 2723, 2748, 2752, 2756, 2781, 2785, 2789, 2818, 2822, 2847,
	2851, 2855, 2880, 2884, 2888, 2913, 2917, 2921, 2946, 2950, 2954, 2979, 2983, 2987,
}

// persianCorrected reports whether y is in persianNonLeapCorrection.
func persianCorrected(y int64) bool {
	_, ok := slices.BinarySearch(persianNonLeapCorrection, y)
	return ok
}

// fixedFromPersian is the rata die of y-m-d in the Persian calendar.
func fixedFromPersian(y int64, m, d int) int64 {
	// The new year by the 33 year rule and its corrections, then the
	// months: seven of 31 days, then 30 day ones.
	ny := persianEpoch - 1 + 365*(y-1) + floorDiv(8*y+21, 33)
	if y > 1502 && persianCorrected(y-1) {
		ny--
	}
	before := 31 * (m - 1)
	if m > 7 {
		before = 30*(m-1) + 6
	}
	return ny - 1 + int64(before+d)
}

// persianFromRataDie converts rd to the Persian calendar.
func persianFromRataDie(rd int64) CalendarDate {
	// Find the year by the 33 year rule, correcting its last day.
	y := 1 + floorDiv(33*(rd-persianEpoch+1)+3, 12053)
	doy := 1 + rd - fixedFromPersian(y, 1, 1)
	if doy == 366 && y >= 1502 && persianCorrected(y) {
		y, doy = y+1, 1
	}
	m := int((doy + 30) / 31)
	if doy > 186 {
		m = int((doy - 6 + 29) / 30)
	}
	day := int(rd-fixedFromPersian(y, m, 1)) + 1
	return CalendarDate{
		Era: "ap", Year: y, ExtendedYear: y, Ambiguity: YearCenturyRequired,
		Ordinal: m, Month: m, Day: day, DayOfYear: 31*(m-1) - max(m-7, 0) + day,
	}
}
