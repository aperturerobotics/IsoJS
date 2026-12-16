package cldr

import (
	"slices"
	"strings"

	"github.com/aperturerobotics/isojs/internal/table"
)

// CollatorPrefs are ICU4X's CollatorPreferences: the data locale and the
// collation keywords of a language tag.
type CollatorPrefs struct {
	// Locale is the data locale collation data is looked up by.
	Locale Locale
	// Collation is the "-u-co-" collation type, the data's marker attribute,
	// or empty.
	Collation string
	// CaseFirst is the "-u-kf-" preference.
	CaseFirst CaseFirst
	// Numeric is the "-u-kn-" preference.
	Numeric Numeric
}

// collationTypes are the values CollationType parses, sorted.
var collationTypes = []string{
	"compat", "dict", "ducet", "emoji", "eor", "phonebk", "phonetic", "pinyin", "search", "searchjl",
	"standard", "stroke", "trad", "unihan", "zhuyin",
}

// caseFirstValues and numericValues are the values "kf" and "kn" parse,
// sorted by key.
var (
	caseFirstValues = []table.Entry[string, CaseFirst]{
		{Key: "false", Val: CaseFirstFalse}, {Key: "lower", Val: CaseFirstLower}, {Key: "upper", Val: CaseFirstUpper},
	}
	numericValues = []table.Entry[string, Numeric]{{Key: "false", Val: NumericFalse}, {Key: "true", Val: NumericTrue}}
)

// ParseCollatorPrefs reads the collator preferences of a well-formed BCP 47
// tag as CollatorPreferences::from(&Locale) does. A keyword value must be
// one subtag that the keyword accepts; a bare keyword means "true", which
// only "kn" accepts. Other values leave the preference unset.
func ParseCollatorPrefs(tag string) CollatorPrefs {
	l, _ := ParseLocale(tag)
	p := CollatorPrefs{Locale: l}
	for key, value := range unicodeKeywords(tag) {
		switch key {
		case "co":
			if _, ok := slices.BinarySearch(collationTypes, value); ok {
				p.Collation = value
			}
		case "kf":
			p.CaseFirst = table.Get(caseFirstValues, value)
		case "kn":
			p.Numeric = table.Get(numericValues, value)
		}
	}
	return p
}

// unicodeKeywords returns the keywords of tag's "-u-" extension, each with
// its value: "true" when bare, its value subtags joined with "-", and the
// first occurrence when repeated.
func unicodeKeywords(tag string) map[string]string {
	// flush records the keyword read so far.
	out := map[string]string{}
	parts := strings.Split(strings.ToLower(tag), "-")
	inUnicode := false
	key := ""
	var value []string
	flush := func() {
		if key == "" {
			return
		}
		if _, ok := out[key]; !ok {
			v := strings.Join(value, "-")
			if v == "" {
				v = "true"
			}
			out[key] = v
		}
		key, value = "", nil
	}

	// Read keys and values inside "-u-", up to a private use "-x-".
	for _, p := range parts[1:] {
		switch {
		case len(p) == 1:
			flush()
			inUnicode = p == "u"
			if p == "x" {
				return out
			}
		case !inUnicode:
		case len(p) == 2:
			flush()
			key = p
		case key != "":
			value = append(value, p)
		}
	}
	flush()
	return out
}
