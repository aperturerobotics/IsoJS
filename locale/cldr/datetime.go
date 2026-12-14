package cldr

import (
	"fmt"
	"math/bits"
	"strconv"
	"strings"
	"unicode/utf8"
)

// dtPart is a resolved pattern part: its packed patterns and the fixups
// iter_items applies to its fields.
type dtPart struct {
	packed    *dtPacked
	alignment Alignment
	isTime    bool
	hour      byte // the hour symbol to use, zero to keep the pattern's
}

// DateTimeFormatter formats dates, times and zones as ICU4X's
// DateTimeFormatter does. It is immutable once built.
type DateTimeFormatter struct {
	cal       Calendar
	raw       dtRaw
	date      *dtPart
	time      *dtPart
	zone      *dtZone
	glue      []dtGlueItem
	years     *dtYearNames
	months    *dtMonthNames
	weekdays  []string
	periods   []string
	loaded    [4]string // the loaded attribute per names kind
	numeric   bool
	symbols   DecimalSymbols
	digits    [10]rune
	hasDigits bool
}

// The names kinds a formatter loads one length of.
const (
	dtNamesYear = iota
	dtNamesMonth
	dtNamesWeekday
	dtNamesDayPeriod
)

// NewDateTimeFormatter builds a formatter for tag, the preferences p and
// the field set b, as ICU4X's DateTimeFormatter::try_new does with
// b.build_composite().
func NewDateTimeFormatter(tag string, p DateTimePrefs, b FieldSetBuilder) (*DateTimeFormatter, error) {
	// Build the field set, then read the locale's preferences.
	raw, err := b.build()
	if err != nil {
		return nil, err
	}

	// The hour cycle and calendar: the preferences, else the tag's.
	l, nu := ParseLocale(tag)
	kw := unicodeKeywords(tag)
	hc := p.HourCycle
	if hc == HourCycleNone {
		hc = map[string]HourCycle{"h11": HourCycleH11, "h12": HourCycleH12, "h23": HourCycleH23, "c12": HourCycleClock12, "c24": HourCycleClock24}[kw["hc"]]
	}
	cp := ParseCalendarPrefs(tag)
	if a := calendarAlgorithm(p.Calendar); a != "" {
		cp.Algorithm = a
	}

	// Start the formatter in the resolved calendar.
	f := &DateTimeFormatter{cal: cp.Resolve(), raw: raw}
	t := datetime()
	ci := dtCalendarData[f.cal]
	length := raw.length
	if length == LengthNone {
		length = LengthMedium
	}
	f.raw.length = length

	// The hour symbol a preference selects; Clock12 follows the region.
	var hour byte
	switch hc {
	case HourCycleH11:
		hour = 'K'
	case HourCycleH12:
		hour = 'h'
	case HourCycleH23, HourCycleClock24:
		hour = 'H'
	case HourCycleClock12:
		region := l.Region
		if r, ok := subdivisionRegion(kw["rg"]); ok {
			region = r
		}
		hour = 'h'
		if region == "JP" {
			hour = 'K'
		}
	}

	// A weekday and time without an hour cycle preference may have an
	// overlap pattern, which stands alone.
	if raw.date == DateE && raw.time && raw.zone == ZoneNone && hc == HourCycleNone {
		if p, ok := t.dates[ci].lookup("ej", l); ok {
			f.time = &dtPart{packed: p, alignment: raw.alignment, isTime: true}
		}
	}

	// Otherwise the date pattern, the time pattern and their glue.
	if f.time == nil {
		if raw.date != DateNone {
			p, ok := t.dates[ci].lookup(dtDateAttrs[raw.date], l)
			if !ok {
				return nil, ErrDatetimeData
			}
			f.date = &dtPart{packed: p, alignment: raw.alignment}
		}
		if raw.time {
			var p *dtPacked
			ok := false
			switch hour {
			case 'K', 'h':
				p, ok = t.times.lookup("h", l)
			case 'H':
				p, ok = t.times.lookup("h0", l)
			}
			if !ok {
				if p, ok = t.times.lookup("j", l); !ok {
					return nil, ErrDatetimeData
				}
			}
			f.time = &dtPart{packed: p, alignment: raw.alignment, isTime: true, hour: hour}
		}
		if raw.zone != ZoneNone {
			if f.zone, err = loadZone(raw.zone, l); err != nil {
				return nil, err
			}
		}

		// Two or three parts take the glue of their type.
		glue := ""
		if f.date != nil {
			glue += "d"
		}
		if f.time != nil {
			glue += "t"
		}
		if f.zone != nil {
			glue += "z"
		}
		if len(glue) > 1 {
			g, ok := t.glue.lookup(dtGlueLengths[length]+glue, l)
			if !ok {
				return nil, ErrDatetimeData
			}
			f.glue = g
		}
	}

	// Load the names the longest variant's fields need, date then time.
	for _, part := range []*dtPart{f.date, f.time} {
		if part == nil {
			continue
		}
		for _, it := range part.packed[dtVariant1][length-1].items {
			if err := f.load(t, ci, l, it); err != nil {
				return nil, err
			}
		}
	}

	// A zone may write its offset, which loads the decimal formatter.
	if f.numeric || f.zone != nil {
		f.numeric = true
		f.symbols, f.digits = Decimal(l, nu)
	}
	return f, nil
}

// dtNameAttr is the names attribute of a field, or "" when the field has
// no names at its length. Format lengths are "3" abbreviated, "4" narrow,
// "5" wide and "6" short; standalone ones add "s"; numeric months are "1".
func dtNameAttr(sym byte, length uint8) (kind int, attr string) {
	// abbr maps lengths one to three to abbreviated, as UTS 35 has it.
	byLength := func(l uint8) string {
		switch l {
		case 3:
			return "3"
		case 4:
			return "5"
		case 5:
			return "4"
		case 6:
			return "6"
		}
		return ""
	}
	abbr := func(l uint8) uint8 {
		if l <= 2 {
			return 3
		}
		return l
	}
	switch sym {
	case 'G', 'U':
		if length >= dtOverrideBase {
			return dtNamesYear, "3"
		}
		if length > 5 {
			return dtNamesYear, ""
		}
		return dtNamesYear, byLength(abbr(length))
	case 'M', 'L':
		if length >= dtOverrideBase {
			return dtNamesMonth, ""
		}
		if length <= 2 {
			return dtNamesMonth, "1"
		}
		if length > 5 {
			return dtNamesMonth, ""
		}
		if sym == 'L' {
			return dtNamesMonth, byLength(length) + "s"
		}
		return dtNamesMonth, byLength(length)
	case 'E', 'e', 'c':
		if length >= dtOverrideBase {
			return dtNamesWeekday, ""
		}
		if sym == 'c' {
			if length < 3 {
				return dtNamesWeekday, ""
			}
			return dtNamesWeekday, byLength(length) + "s"
		}
		return dtNamesWeekday, byLength(abbr(length))
	case 'a', 'b', 'B':
		if length > 5 {
			return dtNamesDayPeriod, ""
		}
		return dtNamesDayPeriod, byLength(abbr(length))
	}
	return -1, ""
}

// load loads the names and numbers field it needs, as load_for_pattern
// does: one length per names kind.
func (f *DateTimeFormatter) load(t *datetimeTables, ci uint8, l Locale, it dtItem) error {
	// Fields with names load them; numeric fields need the decimal symbols.
	if it.sym == 0 {
		return nil
	}
	n := it.length
	override := n >= dtOverrideBase
	switch {
	case it.sym == 'G' && !override && n <= 5,
		it.sym == 'U' && !override && n <= 5,
		(it.sym == 'M' || it.sym == 'L') && n >= 1 && n <= 5,
		(it.sym == 'E' || it.sym == 'e' || it.sym == 'c') && !override && n <= 6,
		(it.sym == 'a' || it.sym == 'b' || it.sym == 'B') && !override && n <= 5:
		if (it.sym == 'e' || it.sym == 'c') && n <= 2 {
			return ErrUnsupportedDatetime
		}
		if it.sym == 'U' || ((it.sym == 'M' || it.sym == 'L') && n <= 2) {
			f.numeric = true
		}
		kind, attr := dtNameAttr(it.sym, n)
		if f.loaded[kind] != "" {
			if f.loaded[kind] != attr {
				return ErrUnsupportedDatetime
			}
			return nil
		}
		ok := false
		switch kind {
		case dtNamesYear:
			f.years, ok = t.years[ci].lookup(attr, l)
		case dtNamesMonth:
			f.months, ok = t.months[ci].lookup(attr, l)
		case dtNamesWeekday:
			f.weekdays, ok = t.weekdays.lookup(attr, l)
		case dtNamesDayPeriod:
			f.periods, ok = t.dayPeriods.lookup(attr, l)
		}
		if !ok {
			return ErrDatetimeData
		}
		f.loaded[kind] = attr
	case override, it.sym == 'r':
	case it.sym == 'y', it.sym == 'u', it.sym == 'A':
		f.numeric = true
	case it.sym == 'd' && n <= 2, it.sym == 'D' && n <= 3, (it.sym == 'F' || it.sym == 'g') && n == 1,
		strings.IndexByte("hHKkms", it.sym) >= 0 && n <= 2:
		f.numeric = true
	default:
		return ErrUnsupportedDatetime
	}
	return nil
}

// dtState is one format call's input in the formatter's calendar.
type dtState struct {
	f    *DateTimeFormatter
	in   DateTimeInput
	date CalendarDate
	b    strings.Builder
}

// Format formats in as the formatter's DateTimeFormatter writes it,
// including ICU4X's fallbacks for missing names.
func (f *DateTimeFormatter) Format(in DateTimeInput) string {
	// Convert the date to the formatter's calendar.
	s := &dtState{f: f, in: in, date: f.cal.FromRataDie(in.RataDie)}

	// Resolve each part's pattern for this input.
	var datePat, timePat *dtPattern
	length := int(f.raw.length) - 1
	if f.date != nil {
		datePat = &f.date.packed[s.dateVariant()][length]
	}
	digits := 0
	if f.time != nil {
		v := dtStandard
		switch p := f.raw.precision; {
		case p == TimeMinute:
			v = dtVariant0
		case p == TimeSecond:
			v = dtVariant1
		case p > TimeSubsecond:
			v, digits = dtVariant1, int(p-TimeSubsecond)
		}
		timePat = &f.time.packed[v][length]
	}
	granularity := uint8(0)
	switch {
	case timePat != nil:
		granularity = timePat.granularity
	case datePat != nil:
		granularity = datePat.granularity
	}

	// Write the parts in the glue's order, or time, date and zone.
	glue := f.glue
	if glue == nil {
		glue = []dtGlueItem{{ph: 0}, {ph: 1}, {ph: 2}}
	}
	for _, g := range glue {
		switch {
		case g.ph < 0:
			s.b.WriteString(g.lit)
		case g.ph == 1 && datePat != nil:
			s.writePattern(datePat, f.date, 0, granularity)
		case g.ph == 0 && timePat != nil:
			s.writePattern(timePat, f.time, digits, granularity)
		case g.ph == 2 && f.zone != nil:
			s.writeZone(in.Zone)
		}
	}
	return s.b.String()
}

// dateVariant is resolve_date_variant: the packed variant the year style
// and the year's ambiguity select.
func (s *dtState) dateVariant() dtVariant {
	// A cyclic year always needs its era-like context.
	amb := s.date.Ambiguity
	if s.date.Cyclic {
		amb = YearEraRequired
	}
	switch s.f.raw.yearStyle {
	case YearStyleWithEra:
		return dtVariant1
	case YearStyleFull:
		if amb == YearEraAndCenturyRequired || amb == YearEraRequired {
			return dtVariant1
		}
		return dtVariant0
	case YearStyleNoEra:
		if amb == YearUnambiguous || amb == YearEraRequired {
			return dtStandard
		}
		return dtVariant0
	}
	switch amb {
	case YearCenturyRequired:
		return dtVariant0
	case YearEraAndCenturyRequired:
		return dtVariant1
	}
	return dtStandard
}

// writePattern writes p's items with part's fixups and digits fraction
// digits, as ItemsAndOptions::iter_items yields them.
func (s *dtState) writePattern(p *dtPattern, part *dtPart, digits int, granularity uint8) {
	for _, it := range p.items {
		if it.sym == 0 {
			s.b.WriteString(it.lit)
			continue
		}
		if part.alignment == AlignmentColumn && it.length == 1 && strings.IndexByte("MLdDFgwWhHKk", it.sym) >= 0 {
			it.length = 2
		}
		if part.hour != 0 && strings.IndexByte("hHKk", it.sym) >= 0 {
			it.sym = part.hour
		}
		if digits > 0 && it.sym == 's' {
			it.digits = uint8(digits)
		}
		s.writeField(it, granularity)
	}
}

// number writes n padded to width digits with the locale's symbols, or in
// ASCII as ICU4X's fallback does when no numeric field loaded them.
func (s *dtState) number(n int64, width int, neg bool) {
	// Format the magnitude, then map the digits and add the sign.
	mag := strconv.FormatUint(absU(n), 10)
	for len(mag) < width {
		mag = "0" + mag
	}
	s.signed(mag, neg || n < 0)
}

// signed writes ASCII digits (and a "." decimal point) with the sign.
func (s *dtState) signed(mag string, neg bool) {
	// Without the decimal formatter, write ASCII.
	f := s.f
	if !f.numeric {
		if neg {
			s.b.WriteByte('-')
		}
		s.b.WriteString(mag)
		return
	}
	if neg {
		s.b.WriteString(f.symbols.MinusPrefix)
	}
	for i := 0; i < len(mag); i++ {
		if mag[i] == '.' {
			s.b.WriteString(f.symbols.Decimal)
			continue
		}
		s.b.WriteRune(f.digits[mag[i]-'0'])
	}
	if neg {
		s.b.WriteString(f.symbols.MinusSuffix)
	}
}

// absU is n's magnitude.
func absU(n int64) uint64 {
	if n < 0 {
		return uint64(-n)
	}
	return uint64(n)
}

// names returns the loaded names of kind for a field, or false when its
// length was not the one loaded.
func (s *dtState) loadedFor(it dtItem) bool {
	kind, attr := dtNameAttr(it.sym, it.length)
	return attr != "" && s.f.loaded[kind] == attr
}

// writeField writes one field, as try_write_field does.
func (s *dtState) writeField(it dtItem, granularity uint8) {
	// Read the year value the field writes: a cyclic year's related ISO
	// year, else the era year.
	d, in, f := &s.date, &s.in, s.f
	n := int(it.length)
	override := it.length >= dtOverrideBase
	yearValue := d.Year
	if d.Cyclic {
		yearValue = d.RelatedISO
	}
	switch it.sym {
	case 'G':
		if d.Cyclic {
			s.b.WriteString("{G}")
			return
		}
		if s.loadedFor(it) && !f.years.cyclic && d.EraIndex < len(f.years.names) {
			s.b.WriteString(f.years.names[d.EraIndex])
			return
		}
		s.b.WriteString(d.Era)
	case 'y':
		if override && yearValue >= 0 {
			s.override(uint32(yearValue), it.length)
			return
		}
		if n == 2 {
			s.number(int64(absU(yearValue)%100), 2, yearValue < 0)
			return
		}
		s.number(yearValue, n, false)
	case 'U':
		if !d.Cyclic {
			s.number(yearValue, 1, false)
			return
		}
		if s.loadedFor(it) && f.years.cyclic && int(d.Year) <= len(f.years.names) {
			s.b.WriteString(f.years.names[d.Year-1])
			return
		}
		s.number(d.RelatedISO, 1, false)
	case 'r':
		if !d.Cyclic {
			s.b.WriteString("{r}")
			return
		}
		mag := strconv.FormatUint(absU(d.RelatedISO), 10)
		for len(mag) < n {
			mag = "0" + mag
		}
		if d.RelatedISO < 0 {
			s.b.WriteByte('-')
		}
		s.b.WriteString(mag)
	case 'u':
		s.number(d.ExtendedYear, n, false)
	case 'M', 'L':
		if override {
			s.override(uint32(d.Month), it.length)
			return
		}
		s.month(it)
	case 'E', 'e', 'c':
		if s.loadedFor(it) {
			if i := d.Weekday % 7; i < len(f.weekdays) {
				s.b.WriteString(f.weekdays[i])
				return
			}
		}
		s.b.WriteString([...]string{"", "mon", "tue", "wed", "thu", "fri", "sat", "sun"}[d.Weekday])
	case 'd':
		if override {
			s.override(uint32(d.Day), it.length)
			return
		}
		s.number(int64(d.Day), n, false)
	case 'F':
		s.number(int64((d.Day-1)/7+1), n, false)
	case 'D':
		s.number(int64(d.DayOfYear), n, false)
	case 'g':
		s.number(in.RataDie+1_721_425, n, false)
	case 'K':
		s.number(int64(in.Hour%12), n, false)
	case 'h':
		h := in.Hour % 12
		if h == 0 {
			h = 12
		}
		s.number(int64(h), n, false)
	case 'H', 'k':
		s.number(int64(in.Hour), n, false)
	case 'm':
		s.number(int64(in.Minute), n, false)
	case 's':
		if it.digits == 0 {
			s.number(int64(in.Second), n, false)
			return
		}
		frac := fmt.Sprintf("%09d", in.Nanosecond)[:it.digits]
		whole := strconv.Itoa(in.Second)
		for len(whole) < n {
			whole = "0" + whole
		}
		s.signed(whole+"."+frac, false)
	case 'A':
		ms := ((in.Hour*60+in.Minute)*60+in.Second)*1000 + in.Nanosecond/1_000_000
		s.number(int64(ms), n, false)
	case 'a', 'b', 'B':
		s.dayPeriod(it, granularity)
	}
}

// month writes a month name or number, as get_name_for_month selects it.
func (s *dtState) month(it dtItem) {
	// Write the loaded names in their kind's form.
	d, m := &s.date, s.f.months
	n := int(it.length)
	idx := d.Month - 1
	if s.loadedFor(it) {
		switch m.kind {
		case dtMonthNumeric:
			s.number(int64(d.Month), n, false)
			return
		case dtMonthLinear:
			if d.Leap == LeapNormal && idx < len(m.names) {
				s.b.WriteString(m.names[idx])
				return
			}
		case dtMonthLeapNumeric, dtMonthLeapNumericWithBase:
			// A leap (or base) month interpolates its number into a pattern.
			pat, offset := -1, 0
			if m.kind == dtMonthLeapNumeric && d.Leap == LeapLeap {
				pat = 0
			}
			if m.kind == dtMonthLeapNumericWithBase {
				switch d.Leap {
				case LeapLeap:
					pat = 0
				case LeapBase:
					pat = 1
				}
				if pat >= len(m.names) {
					pat = -1
				}
				if pat >= 0 {
					offset = int(m.offsets[pat])
				}
			}
			if pat < 0 {
				s.number(int64(d.Month), n, false)
				return
			}
			before, after, found := strings.Cut(m.names[pat], "\x01")
			s.b.WriteString(before)
			if !found {
				return
			}
			if s.f.numeric {
				s.number(int64(d.Month+offset), n, false)
			} else {
				s.number(int64(d.Month), n, false)
			}
			s.b.WriteString(after)
			return
		case dtMonthLeapPattern:
			if idx < len(m.names)-2 {
				name := m.names[idx]
				switch d.Leap {
				case LeapLeap:
					name = strings.Replace(m.names[len(m.names)-2], "\x01", name, 1)
				case LeapBase:
					name = strings.Replace(m.names[len(m.names)-1], "\x01", name, 1)
				}
				s.b.WriteString(name)
				return
			}
		}
	}
	fmt.Fprintf(&s.b, "M%02d", d.Month)
	if d.Leap == LeapLeap {
		s.b.WriteByte('L')
	}
}

// dayPeriod writes a day period name, as get_name_for_day_period picks it.
func (s *dtState) dayPeriod(it dtItem, granularity uint8) {
	// Without names, ICU4X writes AM or PM.
	in, names := &s.in, s.f.periods
	if !s.loadedFor(it) {
		s.b.WriteString(map[bool]string{true: "AM", false: "PM"}[in.Hour < 12])
		return
	}
	get := func(i int) (string, bool) {
		if i < len(names) {
			return names[i], true
		}
		return "", false
	}

	// Flexible periods follow the locale's rules when it has them.
	if it.sym == 'B' {
		if v, ok := get(4); ok && len(v) >= 4 && (len(v) == 4 || utf8.RuneStart(v[4])) {
			raw := uint32(v[0])<<17 | uint32(v[1])<<10 | uint32(v[2])<<3 | uint32(v[3])
			transitions := raw & 0xFFFFFF
			c := bits.OnesCount32(transitions << (31 - in.Hour))
			offset := c - 1
			if c == 0 {
				offset = bits.OnesCount32(transitions) - 1
			}
			if offset == 0 {
				s.b.WriteString(v[4:])
				return
			}
			if name, ok := get(4 + offset); ok {
				s.b.WriteString(name)
				return
			}
		}
	}

	// Midnight and noon at the top of the hour, else am or pm.
	top := false
	switch granularity {
	case 0, 1:
		top = true
	case 2:
		top = in.Minute == 0
	case 3:
		top = in.Minute == 0 && in.Second == 0
	default:
		top = in.Minute == 0 && in.Second == 0 && in.Nanosecond == 0
	}
	if it.sym == 'b' && top {
		if v, ok := get(3); ok && v != "" && in.Hour == 0 {
			s.b.WriteString(v)
			return
		}
		if v, ok := get(2); ok && v != "" && in.Hour == 12 {
			s.b.WriteString(v)
			return
		}
	}
	i := 1
	if in.Hour < 12 {
		i = 0
	}
	if v, ok := get(i); ok {
		s.b.WriteString(v)
		return
	}
	s.b.WriteString(map[bool]string{true: "AM", false: "PM"}[in.Hour < 12])
}

// override writes n in a numbering system override, numeric_override.rs.
func (s *dtState) override(n uint32, length uint8) {
	w := &s.b
	switch length {
	case dtOverrideHanidec:
		for _, c := range strconv.FormatUint(uint64(n), 10) {
			w.WriteRune([]rune("〇一二三四五六七八九")[c-'0'])
		}
	case dtOverrideJpnyear:
		if n == 1 {
			w.WriteString("元")
		} else {
			w.WriteString(strconv.FormatUint(uint64(n), 10))
		}
	case dtOverrideHanidays:
		han := []rune("一二三四五六七八九十")
		switch {
		case n == 0:
			w.WriteString("〇")
		case n <= 10:
			w.WriteString("初")
			w.WriteRune(han[n-1])
		case n <= 19:
			w.WriteRune(han[9])
			w.WriteRune(han[n-11])
		case n == 20:
			w.WriteString("二十")
		case n <= 29:
			w.WriteString("廿")
			w.WriteRune(han[n-21])
		case n == 30:
			w.WriteString("三十")
		case n <= 39:
			w.WriteString("丗")
			w.WriteRune(han[n-31])
		case n == 40:
			w.WriteString("四十")
		case n <= 49:
			w.WriteString("卌")
			w.WriteRune(han[n-41])
		default:
			w.WriteString(strconv.FormatUint(uint64(n), 10))
		}
	case dtOverrideRomanlow:
		switch {
		case n == 0:
			w.WriteString("n")
		case n >= 5000:
			w.WriteString(strconv.FormatUint(uint64(n), 10))
		default:
			for _, m := range []struct {
				v uint32
				s string
			}{{1000, "m"}, {900, "cm"}, {500, "d"}, {400, "cd"}, {100, "c"}, {90, "xc"}, {50, "l"}, {40, "xl"}, {10, "x"}, {9, "ix"}, {5, "v"}, {4, "iv"}, {1, "i"}} {
				for n >= m.v {
					w.WriteString(m.s)
					n -= m.v
				}
			}
		}
	case dtOverrideHebr:
		writeHebrewNumber(w, n)
	}
}

// writeHebrewNumber writes n in Hebrew numerals, as format_hebrew does.
func writeHebrewNumber(w *strings.Builder, n uint32) {
	switch {
	case n == 0:
		w.WriteString("0")
	case n == 1000:
		w.WriteString("אלף")
	case n == 2000:
		w.WriteString("אלפיים")
	case n == 1_000_000:
		w.WriteString("אלף אלפים")
	case n > 1_000_000:
		w.WriteString(strconv.FormatUint(uint64(n), 10))
	case n > 1000:
		rest := n % 1000
		writeHebrewBelow1000(w, n/1000, rest > 0)
		if rest == 0 {
			w.WriteString(" אלפים")
		} else {
			writeHebrewBelow1000(w, rest, false)
		}
	default:
		writeHebrewBelow1000(w, n, false)
	}
}

// writeHebrewBelow1000 writes n below 1000 with its gershayim or geresh,
// adding a geresh after gershayim when forced (a thousands count).
func writeHebrewBelow1000(w *strings.Builder, n uint32, forceGeresh bool) {
	// Spell the hundreds, then the rest.
	units := []rune("אבגדהוזחט")
	tens := []rune("יכלמנסעפצ")
	hundredsNames := [...]string{"", "ק", "ר", "ש", "ת", "תק", "תר", "תש", "תת", "תתק"}
	h := hundredsNames[n/100]
	rem := n % 100
	gershayim := false
	switch {
	case rem == 15 || rem == 16:
		w.WriteString(h)
		w.WriteString("ט״")
		w.WriteRune(map[uint32]rune{15: 'ו', 16: 'ז'}[rem])
		gershayim = true
	case rem/10 != 0 && rem%10 != 0:
		w.WriteString(h)
		w.WriteRune(tens[rem/10-1])
		w.WriteString("״")
		w.WriteRune(units[rem%10-1])
		gershayim = true
	case rem != 0:
		x := units[0]
		if rem/10 != 0 {
			x = tens[rem/10-1]
		} else {
			x = units[rem%10-1]
		}
		if h != "" {
			w.WriteString(h)
			w.WriteString("״")
			w.WriteRune(x)
			gershayim = true
		} else {
			w.WriteRune(x)
			w.WriteString("׳")
		}
	default:
		r := []rune(h)
		switch len(r) {
		case 0:
		case 1:
			w.WriteRune(r[0])
			w.WriteString("׳")
		default:
			w.WriteString(string(r[:len(r)-1]))
			w.WriteString("״")
			w.WriteRune(r[len(r)-1])
			gershayim = true
		}
	}
	if gershayim && forceGeresh {
		w.WriteString("׳")
	}
}
