package regex

// Scanner finds successive matches of one regex in one subject, as a global
// scan does, holding a single matcher and Match for the whole scan where
// FindFrom takes and returns the matcher and allocates a Match per call.
type Scanner struct {
	re    *Regex
	m     *matcher
	match Match
	// inline holds the groups of a pattern with up to three captures.
	inline [4]Range
}

// Scan starts a scan of units. Call Close when the scan ends so the next
// search can reuse the matcher.
func (re *Regex) Scan(units []uint16) *Scanner {
	// Take the matcher, and size the groups inline when they fit.
	in := input{units: units, right: len(units), full: re.fullUnicode}
	sc := &Scanner{re: re, m: takeMatcher(re.prog, in, re.unicode)}
	groups := sc.inline[:]
	if n := len(sc.m.groups) + 1; n <= len(groups) {
		groups = groups[:n:n]
	} else {
		groups = make([]Range, n)
	}
	sc.match = Match{Groups: groups, NamedOrder: re.namedOrder, NamedMap: re.namedMap}
	return sc
}

// Find returns the match FindFrom would at start. The Match and its groups
// are overwritten by the next Find, so read them before calling it again.
func (sc *Scanner) Find(start int) *Match {
	// Run a fresh search from start.
	if start < 0 || start > len(sc.m.subject.units) {
		return nil
	}
	sc.m.reset()
	s, e, ok := sc.m.find(start, sc.re.sticky)
	if !ok {
		return nil
	}
	sc.m.report(sc.match.Groups, s, e)
	return &sc.match
}

// Close returns the matcher for reuse. The Scanner must not be used after.
func (sc *Scanner) Close() {
	putMatcher(sc.m)
	sc.m = nil
}
