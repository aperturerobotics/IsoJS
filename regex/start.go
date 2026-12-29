package regex

import (
	"math/bits"
	"strings"
)

// start.go narrows where an unanchored search tries the program. Like
// regress's start predicate, it reads the IR for the elements a match can
// begin with, so the search skips positions whose code unit cannot begin
// one instead of running the matcher there.

// startSet is the set of code units a match can begin with: ASCII units by
// bit, and every other unit at once by nonASCII, since a surrogate pair and
// a lone surrogate both begin with a unit past ASCII. any marks a pattern
// that can match the empty string or whose start the analysis does not
// narrow, so every position, the end of the input included, may begin a
// match.
type startSet struct {
	ascii      [2]uint64
	singleByte int16
	nonASCII   bool
	any        bool
}

// newStartSet returns the start set of the pattern root.
func newStartSet(root *node) startSet {
	s := startSet{singleByte: -1}
	if s.addFirst(root) {
		s.any = true
		return s
	}

	// Record the exact ASCII byte when only one start byte can match.
	if !s.nonASCII {
		c0, c1 := bits.OnesCount64(s.ascii[0]), bits.OnesCount64(s.ascii[1])
		if c0+c1 == 1 {
			if c0 == 1 {
				s.singleByte = int16(bits.TrailingZeros64(s.ascii[0]))
			} else {
				s.singleByte = int16(64 + bits.TrailingZeros64(s.ascii[1]))
			}
		}
	}
	return s
}

// add records that a match can begin with the code point c.
func (s *startSet) add(c uint32) {
	if c < 128 {
		s.ascii[c>>6] |= 1 << (c & 63)
		return
	}
	s.nonASCII = true
}

// addAll records that a match can begin with any code point.
func (s *startSet) addAll() {
	s.ascii = [2]uint64{^uint64(0), ^uint64(0)}
	s.nonASCII = true
}

// addFirst adds every code point n's first element can be, and reports
// whether n can match without consuming one. Zero width assertions consume
// nothing, so the elements after them begin the match; nodes the analysis
// does not narrow add every code point.
func (s *startSet) addFirst(n *node) bool {
	switch n.kind {
	case nEmpty, nGoal, nStartOfLine, nEndOfLine, nWordBoundary, nLookaround:
		return true
	case nChar:
		s.add(n.c)
		return false
	case nCharSet:
		for _, c := range n.chars {
			s.add(c)
		}
		return false
	case nBracket:
		s.addBracket(n)
		return false
	case nStringSet:
		return s.addStrings(n)
	case nCat:
		for _, k := range n.kids {
			if !s.addFirst(k) {
				return false
			}
		}
		return true
	case nAlt:
		left := s.addFirst(n.kids[0])
		return s.addFirst(n.kids[1]) || left
	case nCapture:
		return s.addFirst(n.kids[0])
	case nLoop:
		return s.addFirst(n.kids[0]) || n.min == 0
	case nMatchAny, nMatchAnyExceptLT:
		s.addAll()
		return false
	}

	// A back reference can match any text or none.
	s.addAll()
	return true
}

// addBracket adds the code points a bracket matches; an inverted one adds
// every code point.
func (s *startSet) addBracket(n *node) {
	if n.invert {
		s.addAll()
		return
	}
	for _, iv := range n.cps.ivs {
		for c := iv.first; c <= iv.last && c < 128; c++ {
			s.add(c)
		}
		if iv.last >= 128 {
			s.nonASCII = true
		}
	}
}

// addStrings adds the first code point of each string of a string set, and
// reports whether one of them is empty. A case folded set adds every code
// point, since its strings are folded only as they are emitted.
func (s *startSet) addStrings(n *node) bool {
	nullable := false
	for _, str := range n.strs {
		switch {
		case len(str) == 0:
			nullable = true
		case n.icase:
			s.addAll()
		default:
			s.add(str[0])
		}
	}
	return nullable
}

// next returns the first position at or after pos where a match can begin,
// stepping as the matcher does, or -1 when none can before the end of in.
// The end itself never begins a match unless s.any, which callers check.
func (s *startSet) next(in *input, pos int) int {
	// Fast path ASCII subjects using SIMD byte search or direct byte checks.
	if in.ascii != "" {
		if s.singleByte >= 0 {
			if pos >= in.right {
				return -1
			}
			if idx := strings.IndexByte(in.ascii[pos:in.right], byte(s.singleByte)); idx >= 0 {
				return pos + idx
			}
			return -1
		}
		for pos < in.right {
			u := in.ascii[pos]
			if s.ascii[u>>6]&(1<<(u&63)) != 0 {
				return pos
			}
			pos++
		}
		return -1
	}
	for pos < in.right {
		u := in.units[pos]
		if u < 128 {
			if s.ascii[u>>6]&(1<<(u&63)) != 0 {
				return pos
			}
			pos++
			continue
		}
		if s.nonASCII {
			return pos
		}
		_, pos, _ = in.nextRight(pos)
	}
	return -1
}

// beginsAtInputStart reports whether every match of n begins with a ^ that
// is not multiline. Such an assertion holds only where no unit lies to the
// left, so a search tries the program at the start of the input alone.
// Lookarounds are not entered, since the root's first element decides.
func beginsAtInputStart(n *node) bool {
	switch n.kind {
	case nStartOfLine:
		return !n.multiline
	case nCat:
		return len(n.kids) != 0 && beginsAtInputStart(n.kids[0])
	case nCapture:
		return beginsAtInputStart(n.kids[0])
	case nAlt:
		return beginsAtInputStart(n.kids[0]) && beginsAtInputStart(n.kids[1])
	}
	return false
}
