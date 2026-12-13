package locale

import (
	"slices"
	"sync"

	"github.com/aperturerobotics/isojs/locale/cldr"
)

// Collate orders two UTF-16 strings for localeCompare as psychoscript's
// collate does with ICU4X, returning -1, 0 or 1. With nil options (a call
// that passed neither locales nor options) it uses the root collation;
// otherwise the collator of the first tag, else en-US, with the options
// overriding the tag's own keywords. A locale without collation data
// orders by code units.
func Collate(a, b []uint16, tags []string, o *CollatorOptions) int {
	// The default collation, which orders lone surrogates after assigned
	// characters as the reference's ICU does.
	if o == nil {
		d := rootCollators()
		if hasLoneSurrogate(a) || hasLoneSurrogate(b) {
			return compareLone(d.full, d.primary, a, b)
		}
		return d.full.Compare(a, b)
	}

	// The requested collator, cached by its inputs.
	tag := "en-US"
	if len(tags) != 0 {
		tag = tags[0]
	}
	c := collatorFor(tag, *o)
	if c == nil {
		return slices.Compare(a, b)
	}
	return c.Compare(a, b)
}

// rootCollators are the default collation at full and primary strength.
var rootCollators = sync.OnceValue(func() (d struct{ full, primary *cldr.Collator }) {
	// Root data always loads; a failure is a broken data blob.
	var err error
	und := cldr.ParseCollatorPrefs("und")
	if d.full, err = cldr.NewCollator(und, cldr.CollatorOptions{}); err != nil {
		panic(err)
	}
	if d.primary, err = cldr.NewCollator(und, cldr.CollatorOptions{Strength: cldr.StrengthPrimary}); err != nil {
		panic(err)
	}
	return d
})

// collatorKey identifies a collator by its tag and resolved options.
type collatorKey struct {
	tag                string
	usage              Usage
	collation          string
	numeric, caseFirst int8
	sensitivity        int8
	ignorePunctuation  bool
	hasCollation       bool
}

// collatorCacheSize bounds the collators kept for reuse; sorting with
// localeCompare builds one per call otherwise.
const collatorCacheSize = 64

// collatorCache holds recently built collators by request, nil for a
// locale whose data doesn't load. It is cleared when full.
type collatorCache struct {
	mu sync.Mutex
	m  map[collatorKey]*cldr.Collator
}

// collators is the process's collator cache; collators are immutable, so
// any VM may share them.
var collators = &collatorCache{m: map[collatorKey]*cldr.Collator{}}

// collatorFor returns the collator for tag and o, or nil when its data
// doesn't load.
func collatorFor(tag string, o CollatorOptions) *cldr.Collator {
	// Key the request by value.
	k := collatorKey{tag: tag, usage: o.Usage, ignorePunctuation: o.IgnorePunctuation, numeric: -1, caseFirst: -1, sensitivity: -1}
	if o.Collation != nil {
		k.collation, k.hasCollation = *o.Collation, true
	}
	if o.Numeric != nil {
		k.numeric = 0
		if *o.Numeric {
			k.numeric = 1
		}
	}
	if o.CaseFirst != nil {
		k.caseFirst = int8(*o.CaseFirst)
	}
	if o.Sensitivity != nil {
		k.sensitivity = int8(*o.Sensitivity)
	}
	return collators.get(k, func() *cldr.Collator { return newCollator(tag, o) })
}

// get returns the cached collator for k, building it with build when
// absent.
func (c *collatorCache) get(k collatorKey, build func() *cldr.Collator) *cldr.Collator {
	// Reuse a cached collator, else build one, clearing a full cache.
	c.mu.Lock()
	defer c.mu.Unlock()
	if v, ok := c.m[k]; ok {
		return v
	}
	v := build()
	if len(c.m) >= collatorCacheSize {
		clear(c.m)
	}
	c.m[k] = v
	return v
}

// namedCollations are the collation option values that select a
// collation type; "standard" and "search" come only from usage.
var namedCollations = map[string]bool{
	"compat": true, "dict": true, "emoji": true, "eor": true, "phonebk": true, "phonetic": true, "pinyin": true,
	"searchjl": true, "stroke": true, "trad": true, "unihan": true, "zhuyin": true,
}

// newCollator builds the collator psychoscript's collate makes for tag and
// o, or nil when its data doesn't load.
func newCollator(tag string, o CollatorOptions) *cldr.Collator {
	// The tag's preferences, with the options overriding its keywords.
	p := cldr.ParseCollatorPrefs(tag)
	if o.Numeric != nil {
		p.Numeric = cldr.NumericFalse
		if *o.Numeric {
			p.Numeric = cldr.NumericTrue
		}
	}
	if o.CaseFirst != nil {
		p.CaseFirst = map[CaseFirst]cldr.CaseFirst{
			CaseFirstUpper: cldr.CaseFirstUpper, CaseFirstLower: cldr.CaseFirstLower, CaseFirstFalse: cldr.CaseFirstFalse,
		}[*o.CaseFirst]
	}
	if o.Collation != nil && namedCollations[*o.Collation] {
		p.Collation = *o.Collation
	}
	if o.Usage == UsageSearch {
		p.Collation = "search"
	}

	// Sensitivity sets the strength and case level; ignorePunctuation shifts
	// variable characters.
	opts := cldr.CollatorOptions{Strength: cldr.StrengthTertiary}
	if o.Sensitivity != nil {
		switch *o.Sensitivity {
		case SensitivityBase:
			opts.Strength = cldr.StrengthPrimary
		case SensitivityAccent:
			opts.Strength = cldr.StrengthSecondary
		case SensitivityCase:
			opts.Strength, opts.CaseLevel = cldr.StrengthPrimary, cldr.CaseLevelOn
		}
	}
	if o.IgnorePunctuation {
		opts.Alternate = cldr.AlternateShifted
	}
	c, err := cldr.NewCollator(p, opts)
	if err != nil {
		return nil
	}
	return c
}

// hasLoneSurrogate reports whether s has a surrogate without its pair.
func hasLoneSurrogate(s []uint16) bool {
	for i := 0; i < len(s); i++ {
		switch u := s[i]; {
		case u < 0xD800 || u > 0xDFFF:
		case u <= 0xDBFF && i+1 < len(s) && s[i+1] >= 0xDC00 && s[i+1] <= 0xDFFF:
			i++
		default:
			return true
		}
	}
	return false
}

// compareLone collates strings with lone surrogates as the reference's ICU
// does, where each weighs like an unassigned code point of its own value.
// ICU4X weighs them as U+FFFD, so each stands in as U+D7FF, the unassigned
// code point just below them, and strings equal at the primary level then
// order by their lone surrogates.
func compareLone(full, primary *cldr.Collator, a, b []uint16) int {
	// Replace each lone surrogate, collecting them in order.
	split := func(s []uint16) (text, lone []uint16) {
		text = make([]uint16, 0, len(s))
		for i := 0; i < len(s); i++ {
			u := s[i]
			switch {
			case u < 0xD800 || u > 0xDFFF:
				text = append(text, u)
			case u <= 0xDBFF && i+1 < len(s) && s[i+1] >= 0xDC00 && s[i+1] <= 0xDFFF:
				text = append(text, u, s[i+1])
				i++
			default:
				text = append(text, 0xD7FF)
				lone = append(lone, u)
			}
		}
		return text, lone
	}

	// Order by the lone surrogates only where the text ties at primary.
	ta, la := split(a)
	tb, lb := split(b)
	if primary.Compare(ta, tb) == 0 && !slices.Equal(la, lb) {
		return slices.Compare(la, lb)
	}
	return full.Compare(ta, tb)
}
