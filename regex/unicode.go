package regex

import (
	"github.com/aperturerobotics/isojs/internal/table"
)

// unicode.go ports regress's case folding (unicode.rs). Under the u flag a
// pattern folds by simple case folding (folds); otherwise by simple
// uppercase mapping (toUppercase), as ECMAScript's Canonicalize says. Bracket
// classes under i always widen through folds, even without u, as regress
// does.

// foldRange maps length code points from start by adding delta to every one
// whose offset from start is a multiple of modulo.
type foldRange struct {
	start, length uint32
	delta         int32
	modulo        uint32
}

// first returns the first code point fr covers.
func (fr foldRange) first() uint32 { return fr.start }

// last returns the last code point fr covers.
func (fr foldRange) last() uint32 { return fr.start + fr.length - 1 }

// addDelta returns cu moved by fr's delta.
func (fr foldRange) addDelta(cu uint32) uint32 { return uint32(int32(cu) + fr.delta) }

// apply maps cu, which fr covers.
func (fr foldRange) apply(cu uint32) uint32 {
	if (cu-fr.first())&(fr.modulo-1) == 0 {
		return fr.addDelta(cu)
	}
	return cu
}

// toInterval returns the interval fr maps to.
func (fr foldRange) toInterval() interval {
	return interval{fr.addDelta(fr.first()), fr.addDelta(fr.last())}
}

// mapThrough maps cu through the sorted ranges, or returns it unchanged.
func mapThrough(table []foldRange, cu uint32) uint32 {
	lo, hi := 0, len(table)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if table[mid].last() < cu {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo < len(table) && table[lo].first() <= cu {
		return table[lo].apply(cu)
	}
	return cu
}

// fold returns cu's simple case fold.
func fold(cu uint32) uint32 {
	if cu < 0x80 {
		if cu >= 'A' && cu <= 'Z' {
			return cu + 32
		}
		return cu
	}
	return mapThrough(folds, cu)
}

// uppercase returns cu's simple uppercase mapping.
func uppercase(cu uint32) uint32 {
	if cu < 0x80 {
		if cu >= 'a' && cu <= 'z' {
			return cu - 32
		}
		return cu
	}
	return mapThrough(toUppercase, cu)
}

// foldCodePoint canonicalizes cu for a case-insensitive comparison.
func foldCodePoint(cu uint32, unicode bool) uint32 {
	if unicode {
		return fold(cu)
	}
	return uppercase(cu)
}

// unfoldThrough returns c and every code point table maps to the same image.
func unfoldThrough(table []foldRange, c uint32) []uint32 {
	// Collect c, its fold, and every code point that folds to the same.
	res := make([]uint32, 1, 4)
	res[0] = c
	fcp := mapThrough(table, c)
	if fcp != c {
		res = append(res, fcp)
	}
	for _, tr := range table {
		to := tr.toInterval()
		if fcp < to.first || fcp > to.last {
			continue
		}
		cp := uint32(int32(fcp) - tr.delta)
		if cp >= tr.first() && cp <= tr.last() && tr.apply(cp) == fcp {
			res = append(res, cp)
		}
	}
	for i := 1; i < len(res); i++ {
		v := res[i]
		j := i - 1
		for j >= 0 && res[j] > v {
			res[j+1] = res[j]
			j--
		}
		res[j+1] = v
	}
	out := res[:1]
	for _, v := range res[1:] {
		if v != out[len(out)-1] {
			out = append(out, v)
		}
	}
	return out
}

// expandCodePoint returns the code points c matches: itself, or with icase
// every code point of its fold class.
func expandCodePoint(c uint32, icase, unicode bool) []uint32 {
	switch {
	case !icase:
		return []uint32{c}
	case unicode:
		return unfoldThrough(folds, c)
	default:
		return unfoldThrough(toUppercase, c)
	}
}

// foldInterval adds the folds of iv's code points to recv.
func foldInterval(iv interval, recv *cpSet) {
	// The fold ranges overlapping iv are contiguous in the sorted table.
	lo, hi := 0, len(folds)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if folds[mid].last() < iv.first {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	for k := lo; k < len(folds) && folds[k].first() <= iv.last; k++ {
		fr := folds[k]
		firstTrans := max(fr.first(), iv.first)
		lastTrans := min(fr.last(), iv.last)
		modulo := fr.modulo
		if modulo == 1 {
			if fr.delta != 0 {
				recv.add(interval{fr.addDelta(firstTrans), fr.addDelta(lastTrans)})
			}
			continue
		}
		offsetStart := firstTrans - fr.first()
		for cu := firstTrans + (modulo-offsetStart%modulo)%modulo; cu <= lastTrans; cu += modulo {
			recv.addOne(fr.addDelta(cu))
		}
	}
}

// unfoldInterval adds to recv every code point that folds into iv.
func unfoldInterval(iv interval, recv *cpSet) {
	for _, tr := range folds {
		to := tr.toInterval()
		if to.last < iv.first || to.first > iv.last {
			continue
		}
		ovFirst := max(to.first, iv.first)
		ovLast := min(to.last, iv.last)
		if tr.modulo == 1 {
			if tr.delta != 0 {
				recv.add(interval{uint32(int32(ovFirst) - tr.delta), uint32(int32(ovLast) - tr.delta)})
			}
			continue
		}
		start := uint32(int32(ovFirst) - tr.delta)
		end := uint32(int32(ovLast) - tr.delta)
		if rem := (start - tr.first()) & (tr.modulo - 1); rem != 0 {
			start += tr.modulo - rem
		}
		for cp := start; cp <= end; cp += tr.modulo {
			if tr.delta != 0 {
				recv.addOne(cp)
			}
		}
	}
}

// addIcaseCodePoints closes set under case folding: it adds every fold of
// its code points, then every code point folding to one of those.
func addIcaseCodePoints(set cpSet) cpSet {
	// Add each interval's case variants.
	folded := set.clone()
	for _, iv := range set.ivs {
		foldInterval(iv, &folded)
	}
	out := folded.clone()
	for _, iv := range folded.ivs {
		unfoldInterval(iv, &out)
	}
	return out
}

// nonasciiFoldsToASCIIWordChar reports whether cp, outside ASCII, folds to an
// ASCII word character: long s to s and the Kelvin sign to k.
func nonasciiFoldsToASCIIWordChar(cp uint32) bool {
	return cp == 0x017F || cp == 0x212A
}

// propertyEscape is what \p{...} names: code points, or under v a set of
// strings.
type propertyEscape struct {
	cps     cpSet
	strings [][]uint32
	isSet   bool
}

// lookupProperty resolves a property escape's body: name is the part before
// '=' (General_Category, Script or Script_Extensions and their aliases), or
// empty for a lone value. A lone value is a binary property, then under v a
// property of strings, then a General_Category value.
func lookupProperty(value, name string, hasName, unicodeSets bool) (propertyEscape, bool) {
	// Resolve name=value, else a lone name as a binary property, a property
	// of strings under v, or a General_Category value.
	found := func(s cpSet, ok bool) (propertyEscape, bool) { return propertyEscape{cps: s}, ok }
	if hasName {
		switch name {
		case "General_Category", "gc":
			return found(stdCategory(value))
		case "Script", "sc":
			return found(stdScript(value))
		case "Script_Extensions", "scx":
			if t, ok := table.Find(scriptExtensions, value); ok {
				return found(cpSetFromPairs(t), true)
			}
			return found(stdScript(value))
		}
		return propertyEscape{}, false
	}
	if s, ok := stdBinary(value); ok {
		return found(s, true)
	}
	if t, ok := table.Find(binaryProperties, value); ok {
		return found(cpSetFromPairs(t), true)
	}
	if unicodeSets {
		if strs, ok := table.Find(stringProperties, value); ok {
			return propertyEscape{strings: strs, isSet: true}, true
		}
	}
	return found(stdCategory(value))
}

// propertyNameKnown reports whether name may precede '=' in a property escape.
func propertyNameKnown(name string) bool {
	switch name {
	case "General_Category", "gc", "Script", "sc", "Script_Extensions", "scx":
		return true
	}
	return false
}
