// Package cldr holds the CLDR data psychoscript formats with, generated from
// ICU4X 2.4's compiled data by conformance/psychoscript/src/bin/cldr-tables.rs,
// and the ICU4X algorithms that read it: locale fallback, the decimal
// formatter's symbol and digit lookups, the collator, a port of
// icu_collator 2.4's comparison over the embedded collation.bin, and the
// calendars of icu_calendar 2.4 with the formatter's calendar choice. Regenerate
// the tables with
//
//	cd conformance/psychoscript && cargo run --release --bin cldr-tables ../../locale/cldr
//
// The testdata files hold ICU4X's own results, which the tests compare against.
package cldr

import "strings"

// Locale is the part of a language tag ICU4X looks data up by, its
// DataLocale: the language, script, region and first variant, and the
// subdivision of a "-u-sd-" keyword. Subtags are in canonical case; an empty
// field is absent, and the language is "und" when unknown.
type Locale struct {
	// Language is the lowercase language subtag, "und" when unknown.
	Language string
	// Script is the title-case script subtag.
	Script string
	// Region is the uppercase region subtag.
	Region string
	// Variant is the tag's first variant, lowercase.
	Variant string
	// Subdivision is the lowercase "-u-sd-" value, a subdivision of Region.
	Subdivision string
}

// undLanguage is the unknown language.
const undLanguage = "und"

// ParseLocale reads the data locale and the "-u-nu-" numbering system of a
// well-formed BCP 47 tag, as ICU4X's LocalePreferences does: a subdivision
// supplies the region when the tag has none, and is dropped when it names a
// different region than the tag's. Callers validate tags first; a malformed
// tag still parses, as far as its subtags fit.
func ParseLocale(tag string) (Locale, string) {
	// Read the language, then the optional script and region, then the
	// variants, up to the first singleton.
	parts := strings.Split(tag, "-")
	l := Locale{Language: strings.ToLower(parts[0])}
	if l.Language == "" || l.Language == "root" {
		l.Language = undLanguage
	}
	i := 1
	if i < len(parts) && len(parts[i]) == 4 && isAlpha(parts[i]) {
		l.Script = strings.ToUpper(parts[i][:1]) + strings.ToLower(parts[i][1:])
		i++
	}
	if i < len(parts) && isRegion(parts[i]) {
		l.Region = strings.ToUpper(parts[i])
		i++
	}
	for ; i < len(parts) && len(parts[i]) > 1; i++ {
		if l.Variant == "" {
			l.Variant = strings.ToLower(parts[i])
		}
	}

	// Read the nu and sd keywords of the "u" extension and stop at private use.
	nu, sd := "", ""
	inUnicode := false
	for ; i < len(parts); i++ {
		p := strings.ToLower(parts[i])
		switch {
		case p == "x":
			i = len(parts)
		case len(p) == 1:
			inUnicode = p == "u"
		case inUnicode && (p == "nu" || p == "sd") && i+1 < len(parts) && len(parts[i+1]) > 2:
			if p == "nu" {
				nu = strings.ToLower(parts[i+1])
			} else {
				sd = strings.ToLower(parts[i+1])
			}
			i++
		}
	}
	l.applySubdivision(sd)
	return l, nu
}

// applySubdivision records sd, a "-u-sd-" value, as ICU4X does: it is the
// region's code followed by a suffix, and gives its region to a tag without
// one; a tag whose region differs keeps its region without the subdivision.
func (l *Locale) applySubdivision(sd string) {
	// Read the region the subdivision begins with; a value without a suffix
	// names no subdivision.
	region := ""
	switch {
	case len(sd) >= 3 && isDigits(sd[:3]):
		region = sd[:3]
	case len(sd) >= 2 && isAlpha(sd[:2]):
		region = strings.ToUpper(sd[:2])
	default:
		return
	}
	if len(sd) == len(region) {
		return
	}

	// Take the region when the tag has none, and keep the subdivision only
	// when the regions agree.
	if l.Region == "" {
		l.Region = region
	}
	if l.Region == region {
		l.Subdivision = sd
	}
}

// String writes l as ICU4X writes a DataLocale.
func (l Locale) String() string {
	// Join the subtags with hyphens, then the subdivision keyword.
	var b strings.Builder
	b.WriteString(l.Language)
	for _, s := range []string{l.Script, l.Region, l.Variant} {
		if s != "" {
			b.WriteByte('-')
			b.WriteString(s)
		}
	}
	if l.Subdivision != "" {
		b.WriteString("-u-sd-")
		b.WriteString(l.Subdivision)
	}
	return b.String()
}

// IsUnknown reports whether l is "und" with no other subtags, where a fallback
// chain ends.
func (l Locale) IsUnknown() bool {
	return l == Locale{Language: undLanguage}
}

// isRegion reports whether s is a region subtag: two letters or three digits.
func isRegion(s string) bool {
	return (len(s) == 2 && isAlpha(s)) || (len(s) == 3 && isDigits(s))
}

// isAlpha reports whether s is all ASCII letters.
func isAlpha(s string) bool {
	for i := range len(s) {
		if c := s[i] | 0x20; c < 'a' || c > 'z' {
			return false
		}
	}
	return true
}

// isDigits reports whether s is all ASCII digits.
func isDigits(s string) bool {
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
