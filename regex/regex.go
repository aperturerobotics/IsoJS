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
	return re
}

// FindFrom returns the leftmost match starting at or after UTF-16 offset
// start, or only at start for a sticky regex.
func (re *Regex) FindFrom(units []uint16, start int) *Match {
	// Run the matcher from start.
	if start < 0 || start > len(units) {
		return nil
	}
	m := takeMatcher(re.prog, input{units: units, right: len(units), full: re.fullUnicode}, re.unicode)
	defer putMatcher(m)
	s, e, ok := m.find(start, re.sticky)
	if !ok {
		return nil
	}

	// Report the whole match and each group that took part, in one
	// allocation with the Match when the groups fit inline.
	var groups []Range
	var match *Match
	switch n := len(m.groups) + 1; {
	case n <= len(matchAlloc2{}.inline):
		a := &matchAlloc2{}
		groups, match = a.inline[:n:n], &a.match
	case n <= len(matchAlloc4{}.inline):
		a := &matchAlloc4{}
		groups, match = a.inline[:n:n], &a.match
	default:
		groups, match = make([]Range, n), &Match{}
	}
	m.report(groups, s, e)
	*match = Match{Groups: groups, NamedOrder: re.namedOrder, NamedMap: re.namedMap}
	return match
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

// matchAlloc2 and matchAlloc4 are a Match with room for the ranges of a
// pattern of up to one or three capture groups, so FindFrom allocates both
// at once. Two sizes keep the common short pattern from paying for room it
// does not use.
type matchAlloc2 struct {
	match  Match
	inline [2]Range
}

type matchAlloc4 struct {
	match  Match
	inline [4]Range
}
