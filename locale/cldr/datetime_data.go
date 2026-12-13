package cldr

import (
	_ "embed"
	"sync"
)

// datetimeBlob is ICU4X 2.4's datetime formatting data without range
// patterns or time zones, as cldr-tables.rs exports it.
//
//go:embed datetime.bin
var datetimeBlob []byte

// dtItem is one item of a datetime pattern: a literal when sym is zero, else
// a field with its symbol letter and length index (1 to 6, or 17 plus a
// numeric override). A fractional second ("DecimalSecond") has sym 's' and
// digits from 1 to 9.
type dtItem struct {
	lit    string
	sym    byte
	length uint8
	digits uint8
}

// The numeric override length indexes: FieldLength::NumericOverride.
const (
	dtOverrideBase     = 17
	dtOverrideHanidec  = dtOverrideBase + 0
	dtOverrideHanidays = dtOverrideBase + 1
	dtOverrideHebr     = dtOverrideBase + 2
	dtOverrideRomanlow = dtOverrideBase + 3
	dtOverrideJpnyear  = dtOverrideBase + 4
)

// dtPattern is a pattern and its time granularity: 0 none, 1 hours, 2
// minutes, 3 seconds, 4 nanoseconds.
type dtPattern struct {
	granularity uint8
	items       []dtItem
}

// dtVariant selects a packed pattern variant, PackedSkeletonVariant.
type dtVariant uint8

// The variants: dates use them for year styles, times for precisions.
const (
	dtStandard dtVariant = iota
	dtVariant0
	dtVariant1
)

// dtPacked is a packed patterns table by variant and length (long, medium,
// short).
type dtPacked [3][3]dtPattern

// dtGlueItem is a glue pattern item: a literal, or placeholder 0 (time), 1
// (date) or 2 (zone) when ph is not negative.
type dtGlueItem struct {
	lit string
	ph  int8
}

// dtYearNames are an era calendar's era names by era index, or a cyclic
// calendar's year names by cyclic year.
type dtYearNames struct {
	cyclic bool
	names  []string
}

// The month name kinds, MonthNames.
const (
	dtMonthLinear = iota
	dtMonthLeapNumeric
	dtMonthLeapNumericWithBase
	dtMonthNumeric
	dtMonthLeapPattern
)

// dtMonthNames are a calendar's month names: linear names; a leap numeric
// pattern; leap and base patterns with offsets; numeric; or names followed
// by the leap and base patterns. Patterns mark the number or name with
// U+0001, and a few leap patterns lack it.
type dtMonthNames struct {
	kind    uint8
	names   []string
	offsets []int8
}

// dtSection is one data marker's distinct tables and their
// "attribute/locale" keys.
type dtSection[T any] struct {
	tables []T
	keys   map[string]uint32
}

// lookup returns the table for attr at the first locale of l's fallback
// chain that has one.
func (s *dtSection[T]) lookup(attr string, l Locale) (T, bool) {
	var t T
	found := false
	Fallback(l, func(c Locale) bool {
		var idx uint32
		if idx, found = s.keys[attr+"/"+c.String()]; found {
			t = s.tables[idx]
		}
		return !found
	})
	return t, found
}

// dtCalendarCount is the number of calendar data sets: buddhist, chinese,
// coptic, dangi, ethiopian, gregorian, hebrew, indian, hijri, japanese,
// persian and roc.
const dtCalendarCount = 12

// datetimeTables are the decoded datetime data.
type datetimeTables struct {
	dates      [dtCalendarCount]dtSection[*dtPacked]
	times      dtSection[*dtPacked]
	glue       dtSection[[]dtGlueItem]
	years      [dtCalendarCount]dtSection[*dtYearNames]
	months     [dtCalendarCount]dtSection[*dtMonthNames]
	weekdays   dtSection[[]string]
	dayPeriods dtSection[[]string]
}

// dtCalendarData maps a calendar to its data set index.
var dtCalendarData = [...]uint8{
	CalendarGregorian:      5,
	CalendarBuddhist:       0,
	CalendarChinese:        1,
	CalendarCoptic:         2,
	CalendarDangi:          3,
	CalendarEthiopic:       4,
	CalendarEthioaa:        4,
	CalendarHebrew:         6,
	CalendarIndian:         7,
	CalendarHijriCivil:     8,
	CalendarHijriTbla:      8,
	CalendarHijriUmmAlQura: 8,
	CalendarISO:            5,
	CalendarJapanese:       9,
	CalendarPersian:        10,
	CalendarROC:            11,
}

// datetime decodes the datetime blob once.
var datetime = sync.OnceValue(func() *datetimeTables {
	return decodeDatetime(datetimeBlob)
})

// str reads a length-prefixed UTF-8 string.
func (r *blobReader) str() string { return string(r.take(r.count())) }

// readSection reads a section's tables with read, then its keys.
func readSection[T any](r *blobReader, read func(*blobReader) T) dtSection[T] {
	s := dtSection[T]{tables: make([]T, r.count())}
	for i := range s.tables {
		s.tables[i] = read(r)
	}
	s.keys = r.keys()
	return s
}

// readPattern reads a pattern's granularity byte and items.
func readPattern(r *blobReader) dtPattern {
	p := dtPattern{granularity: r.u8()}
	b := r.take(r.count())
	for i := 0; i < len(b); {
		switch b[i] {
		case 1:
			p.items = append(p.items, dtItem{sym: b[i+1], length: b[i+2]})
			i += 3
		case 2:
			p.items = append(p.items, dtItem{sym: 's', digits: b[i+1], length: b[i+2]})
			i += 3
		default:
			// Gather the literal run up to the next field.
			j := i
			for j < len(b) && b[j] > 2 {
				j++
			}
			p.items = append(p.items, dtItem{lit: string(b[i:j])})
			i = j
		}
	}
	return p
}

// readPacked reads a packed patterns table.
func readPacked(r *blobReader) *dtPacked {
	var p dtPacked
	for v := range p {
		for l := range p[v] {
			p[v][l] = readPattern(r)
		}
	}
	return &p
}

// readGlue reads a glue pattern.
func readGlue(r *blobReader) []dtGlueItem {
	var g []dtGlueItem
	b := r.take(r.count())
	for i := 0; i < len(b); {
		if b[i] == 1 {
			g = append(g, dtGlueItem{ph: int8(b[i+1])})
			i += 2
			continue
		}
		j := i
		for j < len(b) && b[j] != 1 {
			j++
		}
		g = append(g, dtGlueItem{lit: string(b[i:j]), ph: -1})
		i = j
	}
	return g
}

// readStrings reads a list of strings.
func readStrings(r *blobReader) []string {
	v := make([]string, r.count())
	for i := range v {
		v[i] = r.str()
	}
	return v
}

// readYearNames reads year names.
func readYearNames(r *blobReader) *dtYearNames {
	return &dtYearNames{cyclic: r.u8() == 1, names: readStrings(r)}
}

// readMonthNames reads month names.
func readMonthNames(r *blobReader) *dtMonthNames {
	m := &dtMonthNames{kind: r.u8()}
	switch m.kind {
	case dtMonthLinear, dtMonthLeapPattern:
		m.names = readStrings(r)
	case dtMonthLeapNumeric:
		m.names = []string{r.str()}
	case dtMonthLeapNumericWithBase:
		n := r.count()
		for range n {
			m.offsets = append(m.offsets, int8(r.u8()))
			m.names = append(m.names, r.str())
		}
	case dtMonthNumeric:
	default:
		panic("cldr: unknown month names kind")
	}
	return m
}

// decodeDatetime decodes the blob in the order datetime_blob writes it.
func decodeDatetime(b []byte) *datetimeTables {
	// Check the magic.
	r := &blobReader{b: b}
	if string(r.take(16)) != "ICU4XDATETIME24\x00" {
		panic("cldr: datetime data has the wrong magic")
	}

	// Read the patterns.
	t := &datetimeTables{}
	for i := range t.dates {
		t.dates[i] = readSection(r, readPacked)
	}
	t.times = readSection(r, readPacked)
	t.glue = readSection(r, readGlue)

	// Read the names, then check nothing is left.
	for i := range t.years {
		t.years[i] = readSection(r, readYearNames)
	}
	for i := range t.months {
		t.months[i] = readSection(r, readMonthNames)
	}
	t.weekdays = readSection(r, readStrings)
	t.dayPeriods = readSection(r, readStrings)
	if len(r.b) != 0 {
		panic("cldr: datetime data has trailing bytes")
	}
	return t
}
