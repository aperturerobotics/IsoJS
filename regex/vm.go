package regex

import (
	"slices"
	"strings"
)

// vm.go ports regress's classical backtracking matcher
// (classicalbacktrack.rs) and its UTF-16 and UCS-2 inputs (indexing.rs).
// Positions are UTF-16 code unit offsets. Under u or v the input decodes
// surrogate pairs into one element; otherwise every unit is an element.

// noPos marks an unset capture boundary.
const noPos = -1

// input is the text a match runs over, bounded to [left, right).
type input struct {
	units       []uint16
	ascii       string
	left, right int
	full        bool
}

func isHighSurrogate(u uint16) bool { return u >= 0xD800 && u <= 0xDBFF }

func isLowSurrogate(u uint16) bool { return u >= 0xDC00 && u <= 0xDFFF }

// nextRight returns the element after pos and the position past it.
func (in *input) nextRight(pos int) (uint32, int, bool) {
	// Read the code unit, pairing surrogates in full Unicode mode.
	if pos >= in.right {
		return 0, pos, false
	}
	u := in.units[pos]
	pos++
	if in.full && isHighSurrogate(u) && pos < in.right && isLowSurrogate(in.units[pos]) {
		l := in.units[pos]
		return 0x10000 + (uint32(u)-0xD800)<<10 + uint32(l) - 0xDC00, pos + 1, true
	}
	return uint32(u), pos, true
}

// nextLeft returns the element before pos and the position before it.
func (in *input) nextLeft(pos int) (uint32, int, bool) {
	// Read the code unit before pos, pairing surrogates in full Unicode mode.
	if pos <= in.left {
		return 0, pos, false
	}
	pos--
	u := in.units[pos]
	if in.full && isLowSurrogate(u) && pos > in.left && isHighSurrogate(in.units[pos-1]) {
		h := in.units[pos-1]
		return 0x10000 + (uint32(h)-0xD800)<<10 + uint32(u) - 0xDC00, pos - 1, true
	}
	return uint32(u), pos, true
}

// next steps pos one element in the direction forward picks.
func (in *input) next(pos int, forward bool) (uint32, int, bool) {
	if forward {
		return in.nextRight(pos)
	}
	return in.nextLeft(pos)
}

func isLineTerminator(c uint32) bool { return c == 0xA || c == 0xD || c == 0x2028 || c == 0x2029 }

func isWordChar(c uint32) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}

// groupData is a capture group's bounds, noPos when unset.
type groupData struct{ start, end int }

// loopData is a loop's iteration count and the position its current
// iteration entered at.
type loopData struct{ iters, entry int }

// btKind names a backtrack stack entry.
type btKind uint8

const (
	btExhausted btKind = iota
	btSetPosition
	btSetLoopData
	btSetCaptureGroup
	btEnterNonGreedyLoop
	// btSimpleLoop gives back one element of an opSimpleLoop: pos is the
	// position after the elements still taken, origPos the unit step back
	// (-1 forward, +1 backward), and id how many may still be given back.
	btSimpleLoop
)

// btEntry is a backtrack stack entry; the fields a kind does not name stay
// zero.
type btEntry struct {
	kind    btKind
	ip, pos int
	id      int
	loop    loopData
	group   groupData
	origPos int
}

// matcher runs a program over one input.
type matcher struct {
	prog *program
	in   *input
	// subject is the input of the whole search, which in points at.
	subject     input
	unicode     bool
	savedGroups []groupData
	bts         []btEntry
	loops       []loopData
	groups      []groupData
	// steps counts instructions toward stepLimit.
	steps int
	// aborted is set once steps passes stepLimit; the match then fails.
	aborted bool
	// groupsDirty reports whether a top-level attempt wrote groups without
	// pushing btSetCaptureGroup entries, requiring cleanup if it fails.
	groupsDirty bool
	// wide holds the units of an ASCII subject that widen copied in. It
	// outlives the search, so the next ASCII search reuses its array.
	wide []uint16
}

// stepLimit bounds the instructions one search runs, so a pattern with
// catastrophic backtracking fails instead of hanging.
const stepLimit = 1 << 28

// takeMatcher returns a matcher over in, reusing prog's spare one when no
// other search holds it. Pass it to putMatcher when the search ends.
func takeMatcher(prog *program, in input, unicode bool) *matcher {
	// Reuse the spare matcher's arrays, or start new ones.
	m := prog.spare.Swap(nil)
	if m == nil {
		m = &matcher{prog: prog}
	}
	m.subject = in
	m.in = &m.subject
	m.unicode = unicode
	m.reset()
	return m
}

// reset readies m for a new search of its subject: the step count, the
// backtrack stack, and every loop and group unset.
func (m *matcher) reset() {
	// Clear the step budget and the backtrack stack. The exhausted
	// sentinel at the stack's bottom is never popped, so a stack that
	// holds it already only needs truncating to it.
	m.steps = 0
	m.aborted = false
	m.groupsDirty = false
	if len(m.bts) == 0 {
		m.bts = append(m.bts, btEntry{kind: btExhausted})
	} else {
		m.bts = m.bts[:1]
	}

	// Start every loop and group unset. A pooled matcher already has the
	// room, and reslicing a field in place stores only its length: storing
	// the header slices.Grow returns writes its array pointer into the
	// heap, a write barrier on every search while the collector marks.
	if n := m.prog.loops; cap(m.loops) < n {
		m.loops = make([]loopData, n)
	} else {
		m.loops = m.loops[:n]
	}
	for i := range m.loops {
		m.loops[i] = loopData{entry: m.subject.left}
	}
	if n := m.prog.groups; cap(m.groups) < n {
		m.groups = make([]groupData, n)
	} else {
		m.groups = m.groups[:n]
	}
	for i := range m.groups {
		m.groups[i] = groupData{noPos, noPos}
	}
}

// widen sets m's subject to the ASCII text s, widened into m's own units
// array, so an ASCII subject is searched without a units array of its own.
func (m *matcher) widen(s string) {
	m.wide = slices.Grow(m.wide[:0], len(s))[:len(s)]
	for i := range len(s) {
		m.wide[i] = uint16(s[i])
	}
	m.subject.units = m.wide
	m.subject.ascii = s
}

// SpareWideCap bounds the widened units a spare matcher keeps, 128 KB, as
// spareBacktrackCap bounds its backtrack stack. ScanASCII over text of at
// most this many bytes widens into the kept buffer without allocating.
const SpareWideCap = 1 << 16

// spareBacktrackCap bounds the backtrack stack a spare matcher keeps, about
// 1.2 MB, so one pathological search does not pin its peak for the program's
// life.
const spareBacktrackCap = 1 << 14

// putMatcher leaves m as its program's spare, dropping its reference to the
// subject so the spare does not keep the searched text alive.
func putMatcher(m *matcher) {
	m.subject = input{}
	if cap(m.bts) > spareBacktrackCap {
		m.bts = nil
	}
	if cap(m.wide) > SpareWideCap {
		m.wide = nil
	}
	m.prog.spare.Store(m)
}

// prepareToEnterLoop saves loop id's state and starts an iteration at pos.
func (m *matcher) prepareToEnterLoop(pos, id int) {
	m.bts = append(m.bts, btEntry{kind: btSetLoopData, id: id, loop: m.loops[id]})
	m.loops[id].iters++
	m.loops[id].entry = pos
}

// runLoop decides whether the loop at ip iterates again at pos, returning
// the next instruction or false to backtrack.
func (m *matcher) runLoop(ip, pos int) (int, bool) {
	// Read whether the loop may iterate again or exit; an empty iteration past the minimum fails.
	f := &m.prog.insns[ip]
	ld := &m.loops[f.loop]
	iteration := ld.iters
	taken := iteration < f.max
	notTaken := iteration >= f.min
	if ld.entry == pos && iteration > f.min {
		return 0, false
	}

	// Exit, enter, or try one choice and push the other for backtracking.
	switch {
	case !taken && !notTaken:
		return 0, false
	case !taken:
		return f.target, true
	case !notTaken:
		m.prepareToEnterLoop(pos, f.loop)
		return ip + 1, true
	case !f.greedy:
		orig := ld.entry
		ld.entry = pos
		m.bts = append(m.bts, btEntry{kind: btEnterNonGreedyLoop, ip: ip, origPos: orig, loop: *ld})
		return f.target, true
	}
	m.bts = append(m.bts, btEntry{kind: btSetPosition, ip: f.target, pos: pos})
	m.prepareToEnterLoop(pos, f.loop)
	return ip + 1, true
}

// runLookaround runs the lookaround body after ip at pos and reports
// whether the assertion holds, keeping the body's captures on success.
func (m *matcher) runLookaround(ip, pos int, forward bool) bool {
	// Save the body's capture groups and run it on the same backtrack stack,
	// above a sentinel that ends its backtracking.
	f := &m.prog.insns[ip]
	saveBase := len(m.savedGroups)
	if f.endGroup > f.startGroup {
		m.savedGroups = append(m.savedGroups, m.groups[f.startGroup:f.endGroup]...)
	}
	outerLen := len(m.bts)
	m.bts = append(m.bts, btEntry{kind: btExhausted})
	_, matched := m.tryAtPos(ip+1, pos, forward)

	// Return to the outer stack, whose entries the body left in place. A
	// positive match leaves its captures to backtracking, and any other
	// result restores them.
	m.bts = m.bts[:outerLen]
	saved := m.savedGroups[saveBase:]
	if matched && !f.negate {
		for i, g := range saved {
			m.bts = append(m.bts, btEntry{kind: btSetCaptureGroup, id: f.startGroup + i, group: g})
		}
	} else if len(saved) > 0 {
		copy(m.groups[f.startGroup:f.endGroup], saved)
	}
	m.savedGroups = m.savedGroups[:saveBase]
	return matched != f.negate
}

// tryBacktrack pops the backtrack stack to the next alternative, returning
// false when none is left.
func (m *matcher) tryBacktrack(ip, pos *int) bool {
	for {
		top := len(m.bts) - 1
		bt := &m.bts[top]
		switch bt.kind {
		case btExhausted:
			return false
		case btSetPosition:
			*ip, *pos = bt.ip, bt.pos
			m.bts = m.bts[:top]
			return true
		case btSetLoopData:
			m.loops[bt.id] = bt.loop
			m.bts = m.bts[:top]
		case btSetCaptureGroup:
			m.groups[bt.id] = bt.group
			m.bts = m.bts[:top]
		case btSimpleLoop:
			bt.pos += bt.origPos
			*ip, *pos = bt.ip, bt.pos
			if bt.id--; bt.id == 0 {
				m.bts = m.bts[:top]
			}
			return true
		case btEnterNonGreedyLoop:
			loopIP, orig, data := bt.ip, bt.origPos, bt.loop
			*ip = loopIP + 1
			*pos = data.entry
			id := m.prog.insns[loopIP].loop
			restored := data
			restored.entry = orig
			*bt = btEntry{kind: btSetLoopData, id: id, loop: restored}
			m.loops[id] = data
			m.prepareToEnterLoop(*pos, id)
			return true
		}
	}
}

// foldEquals compares two elements case-insensitively.
func (m *matcher) foldEquals(a, b uint32) bool {
	return a == b || foldCodePoint(a, m.unicode) == foldCodePoint(b, m.unicode)
}

// backref matches group g's text at pos in the given direction.
func (m *matcher) backref(g groupData, pos *int, forward, icase bool) bool {
	// Compare the captured text exactly, or by simple case folding.
	if !icase {
		n := g.end - g.start
		if forward {
			if *pos+n > m.in.right {
				return false
			}
			for i := 0; i < n; i++ {
				if m.in.units[g.start+i] != m.in.units[*pos+i] {
					return false
				}
			}
			*pos += n
			return true
		}
		if *pos-n < m.in.left {
			return false
		}
		for i := 0; i < n; i++ {
			if m.in.units[g.start+i] != m.in.units[*pos-n+i] {
				return false
			}
		}
		*pos -= n
		return true
	}
	sub := &input{units: m.in.units, left: g.start, right: g.end, full: m.in.full}
	refPos := g.start
	if !forward {
		refPos = g.end
	}
	for {
		c1, np, ok := sub.next(refPos, forward)
		if !ok {
			return true
		}
		refPos = np
		c2, np2, ok := m.in.next(*pos, forward)
		if !ok || !m.foldEquals(c1, c2) {
			return false
		}
		*pos = np2
	}
}

// matchElem consumes the one element at pos that in, an opChar, opCharSet,
// opBracket, opMatchAny or opMatchAnyExceptLT, accepts.
func (m *matcher) matchElem(in *insn, pos *int, forward bool) bool {
	// Read the element, then test it against the instruction's set.
	c, np, ok := m.in.next(*pos, forward)
	if !ok {
		return false
	}
	switch in.op {
	case opChar:
		ok = c == in.c
	case opCharSet:
		ok = slices.Contains(in.chars, c)
	case opBracket:
		if c < 128 {
			ok = in.ascii[c>>6]&(1<<(c&63)) != 0
		} else {
			ok = in.cps.contains(c) != in.invert
		}
	case opMatchAnyExceptLT:
		ok = !isLineTerminator(c)
	}

	// Step past an accepted element.
	if ok {
		*pos = np
	}
	return ok
}

// simpleLoop runs the greedy one element loop at ip from pos, taking as
// many elements as max allows, and returns the position after them or false
// when fewer than min match. Each element spans one code unit (emit checks
// that), so giving one back is one unit step, kept in a single backtrack
// entry rather than two per iteration.
func (m *matcher) simpleLoop(ip, pos int, forward bool) (int, bool) {
	// Take elements while the element at ip+2, after the general loop's
	// opEnterLoop, matches; each counts as a step of the budget.
	f := &m.prog.insns[ip]
	elem := &m.prog.insns[ip+2]
	n := 0
	for n < f.max && m.matchElem(elem, &pos, forward) {
		n++
	}
	m.steps += n
	if n < f.min {
		return 0, false
	}

	// Record how many elements past min may be given back.
	if n > f.min {
		back := -1
		if !forward {
			back = 1
		}
		m.bts = append(m.bts, btEntry{kind: btSimpleLoop, ip: f.target, pos: pos, origPos: back, id: n - f.min})
	}
	return pos, true
}

// tryAtPos runs the program from ip at pos, returning the end position.
func (m *matcher) tryAtPos(ip, pos int, forward bool) (int, bool) {
	insns := m.prog.insns
	for {
		m.steps++
		if m.steps > stepLimit {
			m.aborted = true
		}
		ok := !m.aborted
		if ok {
			in := &insns[ip]
			switch in.op {
			case opChar, opCharSet, opBracket, opMatchAny, opMatchAnyExceptLT:
				ok = m.matchElem(in, &pos, forward)
			case opWordBoundary:
				word := func(c uint32, present bool) bool {
					return present && (isWordChar(c) || in.unicodeIcase && nonasciiFoldsToASCIIWordChar(c))
				}
				l, _, lok := m.in.nextLeft(pos)
				r, _, rok := m.in.nextRight(pos)
				ok = (word(l, lok) != word(r, rok)) != in.invert
			case opStartOfLine:
				l, _, present := m.in.nextLeft(pos)
				ok = !present || in.multiline && isLineTerminator(l)
			case opEndOfLine:
				r, _, present := m.in.nextRight(pos)
				ok = !present || in.multiline && isLineTerminator(r)
			case opJump:
				ip = in.target
				continue
			case opBeginCapture:
				g := &m.groups[in.group]
				if len(m.bts) > 1 {
					m.bts = append(m.bts, btEntry{kind: btSetCaptureGroup, id: in.group, group: *g})
				} else {
					m.groupsDirty = true
				}
				if forward {
					g.start = pos
				} else {
					g.end = pos
				}
			case opEndCapture:
				g := &m.groups[in.group]
				if forward {
					g.end = pos
				} else {
					g.start = pos
				}
			case opResetCapture:
				g := &m.groups[in.group]
				if len(m.bts) > 1 {
					m.bts = append(m.bts, btEntry{kind: btSetCaptureGroup, id: in.group, group: *g})
				} else {
					m.groupsDirty = true
				}
				*g = groupData{noPos, noPos}
			case opBackRef:
				if g := m.groups[in.group]; g.start != noPos && g.end != noPos {
					ok = m.backref(g, &pos, forward, in.icase)
				}
			case opLookahead, opLookbehind:
				if m.runLookaround(ip, pos, in.op == opLookahead) {
					ip = in.target
					continue
				}
				ok = false
			case opAlt:
				m.bts = append(m.bts, btEntry{kind: btSetPosition, ip: in.target, pos: pos})
			case opEnterLoop:
				m.loops[in.loop].iters = 0
				next, taken := m.runLoop(ip, pos)
				if taken {
					ip = next
					continue
				}
				ok = false
			case opSimpleLoop:
				// Under u or v a wide element can pair surrogates, so it
				// runs as the general loop that follows.
				if !m.in.full || in.narrow {
					if pos, ok = m.simpleLoop(ip, pos, forward); ok {
						ip = in.target
						continue
					}
				}
			case opLoopAgain:
				next, taken := m.runLoop(in.target, pos)
				if taken {
					ip = next
					continue
				}
				ok = false
			case opGoal:
				m.bts = m.bts[:1]
				return pos, true
			case opJustFail:
				ok = false
			}
		}
		if ok {
			ip++
			continue
		}
		if !m.tryBacktrack(&ip, &pos) {
			if m.groupsDirty && len(m.bts) == 1 {
				for i := range m.groups {
					m.groups[i] = groupData{noPos, noPos}
				}
				m.groupsDirty = false
			}
			return 0, false
		}
	}
}

// find returns the first match starting at or after start, or only at
// start when anchored, with every group's bounds.
func (m *matcher) find(start int, anchored bool) (int, int, bool) {
	// Unless anchored or the pattern can match empty, try only positions
	// whose unit can begin a match.
	pos := start
	skip := !anchored && !m.prog.start.any

	// A pattern that begins with a ^ that is not multiline can match only
	// where no unit lies to the left, so try that position once.
	if m.prog.inputStart {
		if _, _, present := m.in.nextLeft(pos); present {
			return 0, 0, false
		}
		anchored, skip = true, false
	}

	// Fast path ASCII subjects with an exact leading literal prefix.
	if m.in.ascii != "" && len(m.prog.prefix) > 0 {
		pref := m.prog.prefix
		prefIP := m.prog.prefixIP
		goalOnly := m.prog.insns[prefIP].op == opGoal
		if anchored {
			if pos+len(pref) > m.in.right || m.in.ascii[pos:pos+len(pref)] != pref {
				return 0, 0, false
			}
			if goalOnly {
				return pos, pos + len(pref), true
			}
			if end, ok := m.tryAtPos(prefIP, pos+len(pref), true); ok {
				return pos, end, true
			}
			return 0, 0, false
		}
		for pos <= m.in.right-len(pref) {
			idx := strings.Index(m.in.ascii[pos:m.in.right], pref)
			if idx < 0 {
				return 0, 0, false
			}
			pos += idx
			if goalOnly {
				return pos, pos + len(pref), true
			}
			if end, ok := m.tryAtPos(prefIP, pos+len(pref), true); ok {
				return pos, end, true
			}
			if m.aborted {
				return 0, 0, false
			}
			pos++
		}
		return 0, 0, false
	}

	// Run the general search loop over candidate positions.
	for {
		if skip {
			if pos = m.prog.start.next(m.in, pos); pos < 0 {
				return 0, 0, false
			}
		}
		if end, ok := m.tryAtPos(0, pos, true); ok {
			return pos, end, true
		}
		if anchored || m.aborted {
			return 0, 0, false
		}
		_, np, ok := m.in.nextRight(pos)
		if !ok {
			return 0, 0, false
		}
		pos = np
	}
}
