package regex

// Regex is a compiled ECMAScript regular expression.
type Regex struct {
	prog *program
	// unicode is the u flag, which folds by case folding rather than by
	// uppercase mapping.
	unicode bool
	// fullUnicode is u or v: the input decodes surrogate pairs.
	fullUnicode bool
	sticky      bool
	namedOrder  []string
	namedMap    map[string][]int
	// namedIdx holds, for each name in namedOrder, the group indices that
	// carry it, so a caller walking the names needs no map lookup.
	namedIdx [][]int
}

// newRegex wraps prog, indexing its group names as psychoscript does: each
// distinct name in group order, with every group index that carries it.
func newRegex(prog *program, unicode, fullUnicode, sticky bool) *Regex {
	re := &Regex{prog: prog, unicode: unicode, fullUnicode: fullUnicode, sticky: sticky}
	for i, name := range prog.names {
		if name == "" {
			continue
		}
		if re.namedMap == nil {
			re.namedMap = map[string][]int{}
		}
		if _, seen := re.namedMap[name]; !seen {
			re.namedOrder = append(re.namedOrder, name)
		}
		re.namedMap[name] = append(re.namedMap[name], i+1)
	}

	// List each name's indices in name order, from the finished map.
	for _, name := range re.namedOrder {
		re.namedIdx = append(re.namedIdx, re.namedMap[name])
	}
	return re
}

// FindFrom is FindIn into a new Match, for a caller that keeps the match.
func (re *Regex) FindFrom(units []uint16, start int) *Match {
	m, ok := re.FindIn(units, start, nil)
	if !ok {
		return nil
	}
	return &m
}

// Names returns a Match with the pattern's group names and no ranges, for a
// caller that keeps the ranges of many matches itself.
func (re *Regex) Names() Match {
	return Match{NamedOrder: re.namedOrder, NamedMap: re.namedMap, NamedIdx: re.namedIdx}
}

// FindIn returns the leftmost match at or after the code unit start, or
// only at start for a sticky regex, and false when there is none. The match's ranges, the whole match then each
// capture group, go into groups when its capacity holds them and into a new
// slice otherwise, so a caller that keeps groups and the Match on its stack
// finds a match without allocating. The Match shares groups' array, so it
// is valid until the caller reuses groups.
func (re *Regex) FindIn(units []uint16, start int, groups []Range) (Match, bool) {
	// Run the matcher from start.
	if start < 0 || start > len(units) {
		return Match{}, false
	}
	m := takeMatcher(re.prog, input{units: units, right: len(units), full: re.fullUnicode}, re.unicode)
	defer putMatcher(m)
	return re.report(m, start, groups)
}

// FindInASCII is FindIn over the ASCII text s, whose code units are its
// bytes. The matcher widens s into an array it keeps between searches, so
// a caller with a short ASCII subject neither decodes nor caches its units.
// The cost is one pass over s per call, so a caller that searches one long
// text many times should decode it once and call FindIn instead.
func (re *Regex) FindInASCII(s string, start int, groups []Range) (Match, bool) {
	// Widen the text into the matcher, then run it from start.
	if start < 0 || start > len(s) {
		return Match{}, false
	}
	m := takeMatcher(re.prog, input{right: len(s), full: re.fullUnicode}, re.unicode)
	defer putMatcher(m)
	m.widen(s)
	return re.report(m, start, groups)
}

// report runs m, reset over its subject, from start and returns the match
// with its ranges in groups as FindIn describes.
func (re *Regex) report(m *matcher, start int, groups []Range) (Match, bool) {
	// Find the match.
	s, e, ok := m.find(start, re.sticky)
	if !ok {
		return Match{}, false
	}

	// Report the whole match and each group that took part.
	n := len(m.groups) + 1
	if cap(groups) < n {
		groups = make([]Range, n)
	}
	groups = groups[:n]
	m.report(groups, s, e)
	return Match{Groups: groups, NamedOrder: re.namedOrder, NamedMap: re.namedMap, NamedIdx: re.namedIdx}, true
}

// report fills groups, one longer than m's capture groups, with the match
// from s to e and each group that took part, clearing the rest.
func (m *matcher) report(groups []Range, s, e int) {
	groups[0] = Range{Start: s, End: e, Valid: true}
	for i, g := range m.groups {
		r := Range{}
		if g.start != noPos && g.end != noPos {
			r = Range{Start: g.start, End: g.end, Valid: true}
		}
		groups[i+1] = r
	}
}
