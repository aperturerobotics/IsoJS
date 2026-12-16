package cldr

import (
	"strings"

	"github.com/aperturerobotics/isojs/internal/table"
)

// Fallback calls yield with each locale ICU4X's language-priority
// LocaleFallbacker steps through from l, ending with "und", until yield
// returns false. It ports icu_locale_fallback 2.4's normalize and
// step_language over the generated likely subtags and parents: the first
// locale drops a script the language and region imply; each step then drops,
// in turn, the subdivision, the variant (restored once the region goes), the
// region (moving to an explicit parent when one is listed, and keeping a
// script the language alone doesn't imply), and finally the language.
func Fallback(l Locale, yield func(Locale) bool) {
	walk(l, false, yield)
}

// FallbackScript calls yield with each locale ICU4X's script-priority
// LocaleFallbacker steps through from l, ending with "und", until yield
// returns false; collation data falls back this way. It ports normalize and
// step_script: after the subdivision, variant and region go, a script the
// language implies goes and the region comes back, so "sr-Latn-ME" reaches
// "sr-ME" before "und-Latn"; a locale whose script differs from its
// language's moves to "und" with the script kept, then drops it.
func FallbackScript(l Locale, yield func(Locale) bool) {
	walk(l, true, yield)
}

// walk normalizes l and steps it to "und" with the given priority.
func walk(l Locale, script bool, yield func(Locale) bool) {
	// Normalize: keep only a subdivision of the region, and drop a script the
	// language and region imply. maxScript is the locale's script, written or
	// implied, which the region step keeps when the language alone implies
	// another. Script priority always resolves the implied script.
	if l.Subdivision != "" && (l.Region == "" || !strings.HasPrefix(l.Subdivision, strings.ToLower(l.Region)) || strings.HasSuffix(l.Subdivision, "zzzz")) {
		l.Subdivision = ""
	}
	defaultScript := ""
	if l.Script != "" || l.Region != "" || script {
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
		if script {
			f.stepScript(&l)
		} else {
			f.step(&l)
		}
	}
}

// fallbacker is the state of one fallback chain: the script the locale had
// after normalizing, and the subdivision, variant and region a step set
// aside.
type fallbacker struct {
	maxScript         string
	backupVariant     string
	backupSubdivision string
	backupRegion      string
}

// step moves l to the next locale of its chain, as step_language does.
func (f *fallbacker) step(l *Locale) {
	switch {
	case l.Subdivision != "":
		f.backupSubdivision, l.Subdivision = l.Subdivision, ""
	case l.Variant != "":
		f.backupVariant, l.Variant = l.Variant, ""
	case f.explicitParent(l):
	case l.Region != "":
		f.dropRegion(l)
	default:
		l.Script, l.Language = "", undLanguage
	}
}

// stepScript moves l to the next locale of its chain, as step_script does.
func (f *fallbacker) stepScript(l *Locale) {
	switch {
	case l.Subdivision != "":
		f.backupSubdivision, l.Subdivision = l.Subdivision, ""
	case l.Variant != "":
		f.backupVariant, l.Variant = l.Variant, ""
	case f.explicitParent(l):
	case l.Region != "":
		f.backupRegion = l.Region
		f.dropRegion(l)
	case l.Language != undLanguage:
		// Drop a script the language implies and bring the region back, or
		// else move to "und" in the locale's script.
		if l.Script != "" && table.Get(likelyScript, l.Language) == l.Script {
			l.Script = ""
			if f.backupRegion != "" {
				l.Region, f.backupRegion = f.backupRegion, ""
				l.Subdivision, f.backupSubdivision = f.backupSubdivision, ""
				l.Variant, f.backupVariant = f.backupVariant, ""
			}
			return
		}
		l.Language, l.Script = undLanguage, f.maxScript
		if l.Script != "" {
			l.Variant, f.backupVariant = f.backupVariant, ""
		}
	default:
		l.Script = ""
	}
}

// explicitParent moves l to its listed parent locale, restoring the variant,
// and reports whether it had one.
func (f *fallbacker) explicitParent(l *Locale) bool {
	p, ok := table.Find(parents, l.String())
	if ok {
		l.Language, l.Script, l.Region = p.Language, p.Script, p.Region
		l.Variant, f.backupVariant = f.backupVariant, ""
	}
	return ok
}

// dropRegion removes l's region, keeping the locale's script when the
// language alone implies another, and restores the variant.
func (f *fallbacker) dropRegion(l *Locale) {
	l.Script = ""
	if table.Get(likelyScript, l.Language) != f.maxScript {
		l.Script = f.maxScript
	}
	l.Region = ""
	l.Variant, f.backupVariant = f.backupVariant, ""
}

// impliedScript is the likely script of language in region, or of language
// alone when region is empty or has no entry; empty when the language has no
// likely subtags.
func impliedScript(language, region string) string {
	if region != "" {
		if s, ok := table.Find(likelyRegionScript, language+"-"+region); ok {
			return s
		}
	}
	return table.Get(likelyScript, language)
}
