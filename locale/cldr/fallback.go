package cldr

import "strings"

// Fallback calls yield with each locale ICU4X's language-priority
// LocaleFallbacker steps through from l, ending with "und", until yield
// returns false. It ports icu_locale_fallback 2.4's normalize and
// step_language over the generated likely subtags and parents: the first
// locale drops a script the language and region imply; each step then drops,
// in turn, the subdivision, the variant (restored once the region goes), the
// region (moving to an explicit parent when one is listed, and keeping a
// script the language alone doesn't imply), and finally the language.
func Fallback(l Locale, yield func(Locale) bool) {
	// Normalize: keep only a subdivision of the region, and drop a script the
	// language and region imply. maxScript is the locale's script, written or
	// implied, which the region step keeps when the language alone implies
	// another.
	if l.Subdivision != "" && (l.Region == "" || !strings.HasPrefix(l.Subdivision, strings.ToLower(l.Region)) || strings.HasSuffix(l.Subdivision, "zzzz")) {
		l.Subdivision = ""
	}
	defaultScript := ""
	if l.Script != "" || l.Region != "" {
		defaultScript = impliedScript(l.Language, l.Region)
		if l.Script == defaultScript {
			l.Script = ""
		}
	}
	maxScript := l.Script
	if maxScript == "" {
		maxScript = defaultScript
	}

	// Step until the chain reaches "und".
	f := fallbacker{maxScript: maxScript}
	for yield(l) && !l.IsUnknown() {
		f.step(&l)
	}
}

// fallbacker is the state of one fallback chain: the script the locale had
// after normalizing, and the subdivision and variant a step set aside.
type fallbacker struct {
	maxScript         string
	backupVariant     string
	backupSubdivision string
}

// step moves l to the next locale of its chain, as step_language does.
func (f *fallbacker) step(l *Locale) {
	switch {
	case l.Subdivision != "":
		f.backupSubdivision, l.Subdivision = l.Subdivision, ""
	case l.Variant != "":
		f.backupVariant, l.Variant = l.Variant, ""
	default:
		if p, ok := parents[l.String()]; ok {
			l.Language, l.Script, l.Region = p.Language, p.Script, p.Region
			l.Variant, f.backupVariant = f.backupVariant, ""
			return
		}
		if l.Region != "" {
			l.Script = ""
			if likelyScript[l.Language] != f.maxScript {
				l.Script = f.maxScript
			}
			l.Region = ""
			l.Variant, f.backupVariant = f.backupVariant, ""
			return
		}
		l.Script, l.Language = "", undLanguage
	}
}

// impliedScript is the likely script of language in region, or of language
// alone when region is empty or has no entry; empty when the language has no
// likely subtags.
func impliedScript(language, region string) string {
	if region != "" {
		if s, ok := likelyRegionScript[language+"-"+region]; ok {
			return s
		}
	}
	return likelyScript[language]
}
