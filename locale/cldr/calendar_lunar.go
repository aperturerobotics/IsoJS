package cldr

import "math/bits"

// The lunar and lunisolar calendars, ports of ICU4X 2.4's icu_calendar and
// calendrical_calculations: the Hebrew calendar by its keviyot, the Hijri
// calendars by their tabular rules and the Umm al-Qura table, and the
// Chinese and Korean calendars by their tables and ICU4X's mean
// approximation outside them.

// lunarYear is a year of a table-driven lunar calendar: its first day as a
// rata die, its month lengths as bits by ordinal (set for 30 days, else 29)
// and the ordinal of its leap month, 0 for none.
type lunarYear struct {
	newYear int32
	months  uint16
	leap    uint8
}

// monthYear is a lunar year as the day conversion reads it: its first day,
// its month lengths and its leap month's ordinal, 0 for none.
type monthYear struct {
	newYear int64
	months  uint16
	leap    int
}

// daysBefore is the number of days of y before its month with ordinal o,
// counting only the long months among the first twelve, as ICU4X's packed
// years do.
func (y monthYear) daysBefore(o int) int {
	return 29*(o-1) + bits.OnesCount16(y.months&(1<<(o-1)-1)&0x1fff)
}

// length is the number of days in y.
func (y monthYear) length() int {
	n := 13
	if y.leap != 0 {
		n = 14
	}
	return y.daysBefore(n)
}

// monthDay returns the ordinal month and day of y's day of the year doy.
func (y monthYear) monthDay(doy int) (o, day int) {
	o = (doy-1)/30 + 1
	for doy > y.daysBefore(o+1) {
		o++
	}
	return o, doy - y.daysBefore(o)
}

// hebrewHalakim is the number of parts (1/1080 hour) from the start of the
// week to day d (1 for Sunday), hour h and part p.
func hebrewHalakim(d, h, p int64) int64 {
	return ((d-1)*24+h)*1080 + p
}

// The molad arithmetic's constants: the first molad's place in its week,
// the mean lunation and the week, in parts.
var (
	hebrewMoladBeharad = hebrewHalakim(2, 5, 204)
	hebrewLunation     = (29*24+12)*1080 + int64(793)
	hebrewWeek         = int64(1080 * 24 * 7)
)

// hebrewGates are the four gates' thresholds by Metonic cycle position: the
// molad's place in its week picks the keviyah.
var hebrewGates = [4][7]int64{
	{hebrewHalakim(7, 18, 0), hebrewHalakim(1, 9, 204), hebrewHalakim(2, 18, 0), hebrewHalakim(3, 9, 204),
		hebrewHalakim(5, 9, 204), hebrewHalakim(5, 18, 0), hebrewHalakim(6, 9, 204)},
	{hebrewHalakim(7, 18, 0), hebrewHalakim(1, 9, 204), hebrewHalakim(2, 15, 589), hebrewHalakim(3, 9, 204),
		hebrewHalakim(5, 9, 204), hebrewHalakim(5, 18, 0), hebrewHalakim(6, 0, 408)},
	{hebrewHalakim(7, 18, 0), hebrewHalakim(1, 9, 204), hebrewHalakim(2, 15, 589), hebrewHalakim(3, 9, 204),
		hebrewHalakim(5, 9, 204), hebrewHalakim(5, 18, 0), hebrewHalakim(6, 9, 204)},
	{hebrewHalakim(7, 18, 0), hebrewHalakim(1, 20, 491), hebrewHalakim(2, 18, 0), hebrewHalakim(3, 18, 0),
		hebrewHalakim(4, 11, 695), hebrewHalakim(5, 18, 0), hebrewHalakim(6, 20, 491)},
}

// The fourteen keviyot's year types (-1 deficient, 0 regular, 1 complete)
// and first weekdays (2 Monday to 7 Saturday); the last seven are leap.
var (
	hebrewYearTypes = [14]int{-1, 1, 0, 0, 1, -1, 1, -1, 1, 0, -1, 1, -1, 1}
	hebrewStartDays = [14]int64{2, 2, 3, 5, 5, 7, 7, 2, 2, 3, 5, 5, 7, 7}
)

// hebrewYear is a Hebrew year: its first day and keviyah.
type hebrewYear struct {
	newYear int64
	keviyah int
}

// hebrewYearFor computes year y's first day and keviyah from its molad.
func hebrewYearFor(y int64) hebrewYear {
	// Place the molad of Tishrei in its week.
	molad := hebrewMoladBeharad + floorDiv(235*(y-1)+1, 19)*hebrewLunation
	weeks, inWeek := floorDiv(molad, hebrewWeek), floorMod(molad, hebrewWeek)

	// Pick the keviyah by the gates of the year's Metonic position.
	gate := 3
	switch floorMod(y, 19) {
	case 2, 5, 10, 13, 16:
		gate = 0
	case 1, 4, 9, 12, 15:
		gate = 1
	case 7, 18:
		gate = 2
	}
	g := hebrewGates[gate]
	k := 6
	switch {
	case inWeek >= g[0] || inWeek < g[1]:
		k = 0
	case inWeek < g[2]:
		k = 1
	case inWeek < g[3]:
		k = 2
	case inWeek < g[4]:
		k = 3
	case inWeek < g[5]:
		k = 4
	case inWeek < g[6]:
		k = 5
	}
	if gate == 3 {
		k += 7
	}
	if inWeek >= hebrewHalakim(7, 18, 0) {
		weeks++
	}
	return hebrewYear{newYear: hebrewEpoch + weeks*7 + hebrewStartDays[k] - 2, keviyah: k}
}

// leap reports whether y has thirteen months.
func (y hebrewYear) leap() bool {
	return y.keviyah >= 7
}

// length is the number of days in y.
func (y hebrewYear) length() int64 {
	n := int64(354)
	if y.leap() {
		n = 384
	}
	return n + int64(hebrewYearTypes[y.keviyah])
}

// daysBefore is the number of days of y before its month with ordinal o.
func (y hebrewYear) daysBefore(o int) int {
	// Months alternate 30 and 29 days, with Adar I inserted in leap years
	// and Heshvan and Kislev varying with the year type.
	t := hebrewYearTypes[y.keviyah]
	n, extra := o, 0
	if y.leap() && o > 6 {
		n, extra = o-1, 1
	}
	if o > 2 && t == 1 {
		extra++
	}
	if o > 3 && t == -1 {
		extra--
	}
	return 29*(o-1) + n/2 + extra
}

// hebrewFromRataDie converts rd to the Hebrew calendar.
func hebrewFromRataDie(rd int64) CalendarDate {
	// Estimate the year, then correct it by its bounds.
	h := (rd - hebrewEpoch) * 98496 / 35975351
	if rd >= hebrewEpoch {
		h++
	}
	y := hebrewYearFor(h)
	if rd < y.newYear {
		h--
		y = hebrewYearFor(h)
	} else if rd >= y.newYear+y.length() {
		h++
		y = hebrewYearFor(h)
	}

	// Find the month: Adar I is month 5 leap, and Adar II month 6 its base.
	doy := int(min(max(rd, y.newYear), y.newYear+y.length())-y.newYear) + 1
	o := (doy-1)/30 + 1
	for doy > y.daysBefore(o+1) {
		o++
	}
	d := CalendarDate{
		Era: "am", Year: h, ExtendedYear: h, Ambiguity: YearCenturyRequired,
		Ordinal: o, Month: o, Day: doy - y.daysBefore(o), DayOfYear: doy,
	}
	if y.leap() && o >= 6 {
		d.Month--
		switch o {
		case 6:
			d.Leap = LeapLeap
		case 7:
			d.Leap = LeapBase
		}
	}
	return d
}

// hijriTabularYear is year y of the tabular Hijri calendar from epoch:
// months alternate 30 and 29 days, with a 30 day last month in 11 years of
// every 30.
func hijriTabularYear(y, epoch int64) monthYear {
	months := uint16(0b0101_0101_0101)
	if floorMod(14+11*y, 30) < 11 {
		months |= 1 << 11
	}
	return monthYear{newYear: epoch - 1 + 354*(y-1) + floorDiv(3+11*y, 30) + 1, months: months}
}

// hijriYear is year y of the Hijri calendar c, from the Umm al-Qura table
// within its range and the civil tabular rules outside it.
func hijriYear(c Calendar, y int64) monthYear {
	switch c {
	case CalendarHijriTbla:
		return hijriTabularYear(y, hijriEpochThu)
	case CalendarHijriUmmAlQura:
		if i := y - ummAlQuraFirstYear; i >= 0 && i < int64(len(ummAlQuraYears)) {
			e := ummAlQuraYears[i]
			return monthYear{newYear: int64(e.newYear), months: e.months}
		}
	}
	return hijriTabularYear(y, hijriEpochFri)
}

// hijriFromRataDie converts rd to the Hijri calendar c.
func hijriFromRataDie(c Calendar, rd int64) CalendarDate {
	// Estimate the year a few days early, then move to the next if the day
	// is past its end.
	from := rd - 5 - hijriEpochFri
	h := from * 30 / (354*30 + 11)
	if from >= 0 {
		h++
	}
	y := hijriYear(c, h)
	if rd >= y.newYear+int64(y.length()) {
		h++
		y = hijriYear(c, h)
	}

	// Name the year after or before the Hijra.
	doy := int(rd-y.newYear) + 1
	o, day := y.monthDay(doy)
	d := CalendarDate{
		Era: "ah", Year: h, ExtendedYear: h, Ambiguity: YearCenturyRequired,
		Ordinal: o, Month: o, Day: day, DayOfYear: doy,
	}
	if h <= 0 {
		d.Era, d.EraIndex, d.Year = "bh", 1, 1-h
	}
	return d
}

// The mean approximation's constants, in milliseconds: the day, the
// Gregorian year and solar term, the synodic month, the UTC offsets of the
// approximation's meridians, and the epoch solstice and new moon in UTC.
const (
	msDay          = int64(86400000)
	msMeanYear     = msDay * 146097 / 400
	msSolarTerm    = msDay * 146097 / 400 / 12
	msSynodicMonth = int64(86400000 * 295305888531 / 10000000000)
	msUTCPlus8     = msDay * 8 / 24
	msUTCPlus9     = msDay * 9 / 24
	msBeijing      = msDay * 1397 / 180 / 24
)

// moment is a local time as a rata die and milliseconds into the day.
type moment struct {
	rd, ms int64
}

// add returns m moved by ms milliseconds.
func (m moment) add(ms int64) moment {
	t := m.ms + ms
	return moment{m.rd + floorDiv(t, msDay), floorMod(t, msDay)}
}

// onOrBefore is the last moment base plus a whole number of periods that
// falls on or before the end of day rd, as ICU4X's
// periodic_duration_on_or_before computes it. A negative moment exactly at
// midnight keeps ICU4X's denormal form, the day before at 24:00.
func onOrBefore(rd int64, base moment, period int64) moment {
	// Count the periods to the day's last millisecond, then split the
	// moment into a day and a time.
	diff := (rd-base.rd)*msDay - base.ms
	n := floorDiv(diff+msDay-1, period)
	t := base.rd*msDay + base.ms + n*period
	m := moment{rd: t / msDay, ms: t % msDay}
	if t < 0 {
		m.rd--
		m.ms += msDay
	}
	return m
}

// eastAsianMeanYear computes the year related to ISO year related from
// mean solar terms and new moons at the meridian offset ms from UTC, as
// ICU4X does outside its tables: month 11 holds the winter solstice, and
// the first month of a sui without a major solar term is leap.
func eastAsianMeanYear(offset, related int64) monthYear {
	// Start from the last solstice on or before the year and the new moon
	// on or before it.
	solstice := moment{fixedFromGregorian(1999, 12, 22), (7*60 + 44) * 60 * 1000}.add(offset)
	newMoon := moment{fixedFromGregorian(2000, 1, 6), (18*60 + 14) * 60 * 1000}.add(offset)
	major := onOrBefore(gregorianDayBeforeYear(related), solstice, msMeanYear)
	nm := onOrBefore(major.rd, newMoon, msSynodicMonth)
	next := nm.add(msSynodicMonth)

	// Walk to the new year, two major terms on, noting a leap month.
	term, hadLeap := -2, false
	leapHere := func() bool { return next.rd <= major.rd && !hadLeap }
	for term < 0 || leapHere() {
		if leapHere() {
			hadLeap = true
		} else {
			term++
			major = major.add(msSolarTerm)
		}
		nm, next = next, next.add(msSynodicMonth)
	}

	// Walk the year's months, recording their lengths and the leap month.
	y := monthYear{newYear: nm.rd}
	for term < 12 || leapHere() {
		i := term
		if y.leap != 0 {
			i++
		}
		if i < 13 && next.rd-nm.rd == 30 {
			y.months |= 1 << i
		}
		if leapHere() {
			hadLeap = true
			y.leap = term + 1
		} else {
			term++
			major = major.add(msSolarTerm)
		}
		nm, next = next, next.add(msSynodicMonth)
	}

	// The packed year keeps six bits of the new year's offset from 19
	// January.
	jan19 := fixedFromGregorian(related, 1, 19)
	y.newYear = jan19 + (y.newYear-jan19)&0x3f
	return y
}

// eastAsianYear is the Chinese, or with korea the Korean, year related to
// ISO year related: from the tables from 1900 to 2102, and by the mean
// approximation at UTC+8 or UTC+9 after them and Beijing's meridian before.
func eastAsianYear(korea bool, related int64) monthYear {
	// Read the tables, else compute the year at the era's meridian.
	if i := related - lunisolarFirstYear; i >= 0 && i < int64(len(chinaYears)) {
		e := chinaYears[i]
		if korea {
			e = koreaYears[i]
		}
		return monthYear{newYear: int64(e.newYear), months: e.months, leap: int(e.leap)}
	}
	switch {
	case related < lunisolarFirstYear:
		return eastAsianMeanYear(msBeijing, related)
	case korea:
		return eastAsianMeanYear(msUTCPlus9, related)
	}
	return eastAsianMeanYear(msUTCPlus8, related)
}

// eastAsianFromRataDie converts rd to the Chinese or Korean calendar.
func eastAsianFromRataDie(korea bool, rd int64) CalendarDate {
	// The year starts in its related ISO year, so the day is in the year
	// related to its ISO year or the one before.
	related := gregorianYearFromFixed(rd)
	y := eastAsianYear(korea, related)
	if rd < y.newYear {
		related--
		y = eastAsianYear(korea, related)
	}

	// Number the months, a leap month sharing the number before it.
	doy := int(min(rd, y.newYear+int64(y.length()))-y.newYear) + 1
	o, day := y.monthDay(doy)
	d := CalendarDate{
		Cyclic: true, Year: floorMod(related-4, 60) + 1, RelatedISO: related,
		Ordinal: o, Month: o, Day: day, DayOfYear: doy,
	}
	switch {
	case y.leap == 0:
	case o == y.leap:
		d.Month, d.Leap = o-1, LeapLeap
	case o > y.leap:
		d.Month--
	case o+1 == y.leap:
		d.Leap = LeapBase
	}
	return d
}
