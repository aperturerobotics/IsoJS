package cldr

import (
	"strings"

	"github.com/aperturerobotics/isojs/internal/table"
)

// CalendarPrefs are the parts of a language tag that select its calendar:
// the requested algorithm and the region whose preference applies.
type CalendarPrefs struct {
	// Algorithm is the "-u-ca-" value, lowercase with its subtags joined by
	// hyphens, empty when absent.
	Algorithm string
	// Region is the region whose calendar preference applies: the
	// "-u-rg-" override's, else the tag's or its subdivision's, else the
	// likely region of its language and script, else empty.
	Region string
}

// ParseCalendarPrefs reads the calendar preferences of a well-formed BCP 47
// tag as ICU4X's LocalePreferences and locale fallbacker do.
func ParseCalendarPrefs(tag string) CalendarPrefs {
	// Take the region override, else the tag's region, else a likely one.
	l, _ := ParseLocale(tag)
	kw := unicodeKeywords(tag)
	p := CalendarPrefs{Algorithm: kw["ca"], Region: l.Region}
	if rg, ok := subdivisionRegion(kw["rg"]); ok {
		p.Region = rg
	}
	if p.Region == "" {
		if r, ok := table.Find(likelyCalendarRegions, l.Language+"-"+l.Script); ok && l.Script != "" {
			p.Region = r
		} else {
			p.Region = table.Get(likelyCalendarRegions, l.Language)
		}
	}
	return p
}

// Resolve returns the calendar ICU4X's DateTimeFormatter formats with for
// p: a named calendar as requested, and the region's preferred calendar or
// Hijri calendar for none, "iso8601", an unknown value, or a Hijri request
// without a known algorithm.
func (p CalendarPrefs) Resolve() Calendar {
	// The region's preference, else the root's.
	pref := [2]string{rootCalendar, rootHijriCalendar}
	if r, ok := table.Find(regionCalendars, p.Region); ok {
		pref = r
	}
	byName := func(name string) Calendar {
		c, _ := CalendarByName(name)
		return c
	}

	// A named calendar wins; "islamic" alone takes the region's Hijri one.
	switch a := calendarAlgorithm(p.Algorithm); a {
	case "", "iso8601":
		return byName(pref[0])
	case "islamic", "islamic-rgsa":
		return byName(pref[1])
	default:
		return byName(a)
	}
}

// calendarAlgorithm reads a "-u-ca-" value as ICU4X's CalendarAlgorithm
// keyword does, returning its canonical name, or "" when it names none.
func calendarAlgorithm(v string) string {
	// Resolve the aliases, then accept a known calendar, or "islamic" with
	// an optional known algorithm.
	switch v {
	case "islamicc":
		return "islamic-civil"
	case "ethiopic-amete-alem":
		return "ethioaa"
	case "islamic", "islamic-umalqura", "islamic-tbla", "islamic-civil", "islamic-rgsa":
		return v
	}
	if strings.HasPrefix(v, "islamic") {
		return ""
	}
	if _, ok := CalendarByName(v); ok {
		return v
	}
	return ""
}

// subdivisionRegion returns the uppercase region a subdivision id such as
// "gbsct" or "uszzzz" begins with, reporting whether v is one: a two letter
// or three digit region followed by one to four letters or digits.
func subdivisionRegion(v string) (string, bool) {
	// Split off the region, then check the suffix.
	n := 2
	if v != "" && v[0] >= '0' && v[0] <= '9' {
		n = 3
	}
	if len(v) <= n || len(v) > n+4 || !isRegion(v[:n]) {
		return "", false
	}
	for i := n; i < len(v); i++ {
		if c := v[i]; !(c >= '0' && c <= '9') && !(c >= 'a' && c <= 'z') {
			return "", false
		}
	}
	return strings.ToUpper(v[:n]), true
}
