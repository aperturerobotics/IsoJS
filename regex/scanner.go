package regex

// Scanner finds successive matches of one regex in one subject, as a global
// scan does, holding a single matcher for the whole scan where FindIn takes
// and returns the matcher per call. It holds no ranges, so a caller that
// keeps it and its ranges on the stack scans without allocating.
type Scanner struct {
	re *Regex
	m  *matcher
}

// Scan starts a scan of units. Call Close when the scan ends so the next
// search can reuse the matcher.
func (re *Regex) Scan(units []uint16) Scanner {
	in := input{units: units, right: len(units), full: re.fullUnicode}
	return Scanner{re: re, m: takeMatcher(re.prog, in, re.unicode)}
}

// ScanASCII is Scan over the ASCII text s, whose code units are its bytes,
// widened once into the scan's matcher as FindInASCII widens it.
func (re *Regex) ScanASCII(s string) Scanner {
	m := takeMatcher(re.prog, input{right: len(s), full: re.fullUnicode}, re.unicode)
	m.widen(s)
	return Scanner{re: re, m: m}
}

// Find returns the match FindIn would at start, with its ranges in groups
// when its capacity holds them.
func (sc *Scanner) Find(start int, groups []Range) (Match, bool) {
	// Run a fresh search from start.
	if start < 0 || start > len(sc.m.subject.units) {
		return Match{}, false
	}
	sc.m.reset()
	return sc.re.report(sc.m, start, groups)
}

// Close returns the matcher for reuse. The Scanner must not be used after.
func (sc *Scanner) Close() {
	putMatcher(sc.m)
	sc.m = nil
}
