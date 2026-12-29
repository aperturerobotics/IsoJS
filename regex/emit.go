package regex

import (
	"math"
	"slices"
	"sync"
	"sync/atomic"
)

// emit.go ports regress's emitter (emit.rs) without its byte-level
// optimizations: it lowers the IR tree to the instructions the backtracking
// VM in vm.go runs.

// opcode names an instruction.
type opcode uint8

const (
	opGoal opcode = iota
	opJustFail
	opChar
	opCharSet
	opBracket
	opMatchAny
	opMatchAnyExceptLT
	opWordBoundary
	opStartOfLine
	opEndOfLine
	opJump
	opAlt
	opBeginCapture
	opEndCapture
	opResetCapture
	opBackRef
	opLookahead
	opLookbehind
	opEnterLoop
	opLoopAgain
	opSimpleLoop
)

// insn is one instruction; the fields an opcode does not name stay zero.
type insn struct {
	op opcode
	// c is opChar's code point.
	c uint32
	// chars is opCharSet's code points.
	chars []uint32
	// cps and invert are opBracket's set, and ascii is its membership of
	// each code point below 128 with invert applied, so most tests skip the
	// interval search.
	cps   cpSet
	ascii [2]uint64
	// invert also inverts opWordBoundary.
	invert bool
	// unicodeIcase widens opWordBoundary's word characters under u and i.
	unicodeIcase bool
	// multiline widens opStartOfLine and opEndOfLine to line terminators.
	multiline bool
	// target is the jump target of opJump, the secondary branch of opAlt,
	// the continuation of a lookaround, the exit of opEnterLoop, or the
	// opEnterLoop that opLoopAgain returns to.
	target int
	// group is the 0-based group of a capture instruction or opBackRef.
	group int
	// icase folds opBackRef's comparison.
	icase bool
	// negate, startGroup and endGroup describe a lookaround.
	negate               bool
	startGroup, endGroup int
	// loop, min, max and greedy describe opEnterLoop; min and max also
	// describe opSimpleLoop.
	loop     int
	min, max int
	greedy   bool
	// narrow marks an opSimpleLoop whose element matches no code point past
	// U+FFFF, so it spans one code unit even where surrogates pair.
	narrow bool
}

// program is an emitted pattern.
type program struct {
	insns  []insn
	loops  int
	groups int
	// names holds each capture group's name in emission order, empty for an
	// unnamed group, or nil when no group has a name. Inside a lookbehind
	// emission order runs right to left, so as in regress a name can land on
	// another group's index there.
	names []string
	// start is the set of code units a match can begin with; see startSet.
	start startSet
	// prefix holds a leading exact ASCII literal run of opChar instructions
	// starting at instruction 0, and prefixIP is the first instruction after it.
	prefix   string
	prefixIP int
	// inputStart marks a pattern whose every match begins with a ^ that is
	// not multiline, so a match can only begin at the start of the input.
	inputStart bool
	// spare is a matcher a finished search left for the next one, so a
	// search loop such as matchAll reuses its backtrack stack, loop and group
	// arrays. A search takes it with Swap, so searches running at once never
	// share one; the loser of a race builds its own.
	spare atomic.Pointer[matcher]
}

// emitter builds a program.
type emitter struct {
	prog  program
	flags parseFlags
}

// insnScratch holds the growing instruction slices emitProgram builds into,
// so a compile allocates its program's instructions once at their final
// length instead of at each doubling of an append.
// A scratch slice that grew past insnScratchMax instructions is dropped
// rather than kept for the next compile.
var insnScratch = sync.Pool{New: func() any { return new([]insn) }}

const insnScratchMax = 1024

// emitProgram lowers root, the tree parsePattern returned.
func emitProgram(root *node, flags parseFlags) *program {
	// Emit the tree into a reused scratch slice.
	e := &emitter{flags: flags}
	e.prog.start = newStartSet(root)
	e.prog.inputStart = beginsAtInputStart(root)
	scratch := insnScratch.Get().(*[]insn)
	e.prog.insns = (*scratch)[:0]
	e.emit(root)

	// Copy the instructions out at their exact length and return the scratch
	// slice cleared, so it pins no character sets.
	*scratch = e.prog.insns
	e.prog.insns = slices.Clone(e.prog.insns)
	if cap(*scratch) <= insnScratchMax {
		clear(*scratch)
		insnScratch.Put(scratch)
	}

	// Extract an exact leading ASCII opChar prefix for fast ASCII search.
	var pref [64]byte
	pn := 0
	for pn < len(e.prog.insns) && pn < len(pref) {
		in := &e.prog.insns[pn]
		if in.op != opChar || in.c >= 128 {
			break
		}
		pref[pn] = byte(in.c)
		pn++
	}
	if pn > 0 {
		e.prog.prefix = string(pref[:pn])
		e.prog.prefixIP = pn
	}

	// Drop the names when no group has one.
	named := false
	for _, n := range e.prog.names {
		named = named || n != ""
	}
	if !named {
		e.prog.names = nil
	}
	return &e.prog
}

// add appends in and returns its index.
func (e *emitter) add(in insn) int {
	e.prog.insns = append(e.prog.insns, in)
	return len(e.prog.insns) - 1
}

// next returns the index the next instruction will take.
func (e *emitter) next() int { return len(e.prog.insns) }

// emitCodePoint emits a match of one code point of a string set.
func (e *emitter) emitCodePoint(c uint32, icase bool) {
	class := expandCodePoint(c, icase, e.flags.unicode)
	if len(class) == 1 {
		e.add(insn{op: opChar, c: class[0]})
		return
	}
	e.add(insn{op: opCharSet, chars: class})
}

func (e *emitter) emit(n *node) {
	switch n.kind {
	case nEmpty:
	case nGoal:
		e.add(insn{op: opGoal})
	case nChar:
		e.add(insn{op: opChar, c: n.c})
	case nCharSet:
		if len(n.chars) == 0 {
			e.add(insn{op: opJustFail})
		} else {
			e.add(insn{op: opCharSet, chars: n.chars})
		}
	case nCat:
		for _, k := range n.kids {
			e.emit(k)
		}
	case nAlt:
		alt := e.add(insn{op: opAlt})
		e.emit(n.kids[0])
		jump := e.add(insn{op: opJump})
		e.prog.insns[alt].target = e.next()
		e.emit(n.kids[1])
		e.prog.insns[jump].target = e.next()
	case nMatchAny:
		e.add(insn{op: opMatchAny})
	case nMatchAnyExceptLT:
		e.add(insn{op: opMatchAnyExceptLT})
	case nStartOfLine:
		e.add(insn{op: opStartOfLine, multiline: n.multiline})
	case nEndOfLine:
		e.add(insn{op: opEndOfLine, multiline: n.multiline})
	case nWordBoundary:
		e.add(insn{op: opWordBoundary, invert: n.invert, unicodeIcase: n.unicodeIcase})
	case nCapture:
		e.prog.groups++
		e.prog.names = append(e.prog.names, n.name)
		e.add(insn{op: opBeginCapture, group: n.group})
		e.emit(n.kids[0])
		e.add(insn{op: opEndCapture, group: n.group})
	case nBackRef:
		e.add(insn{op: opBackRef, group: n.group - 1, icase: n.icase})
	case nBracket:
		e.add(insn{op: opBracket, cps: n.cps, invert: n.invert, ascii: asciiMembers(n.cps, n.invert)})
	case nStringSet:
		e.emitStringSet(n)
	case nLookaround:
		op := opLookahead
		if n.backwards {
			op = opLookbehind
		}
		la := e.add(insn{op: op, negate: n.negate, startGroup: n.startGroup, endGroup: n.endGroup})
		e.emit(n.kids[0])
		e.add(insn{op: opGoal})
		e.prog.insns[la].target = e.next()
	case nLoop:
		max := n.max
		if max < 0 {
			max = math.MaxInt
		}
		// A greedy loop over one element that sets no capture starts with
		// opSimpleLoop, regress's Loop1CharBody: it runs the element in a
		// tight loop and falls through to the general loop only when the
		// element can span a surrogate pair. Its element sits after the
		// opEnterLoop it falls through to, and both exit past the loop.
		simple := -1
		if n.greedy && n.startGroup == n.endGroup && oneElement(n.kids[0]) {
			simple = e.add(insn{op: opSimpleLoop, min: n.min, max: max, narrow: narrowElement(n.kids[0])})
		}
		enter := e.add(insn{op: opEnterLoop, loop: e.prog.loops, min: n.min, max: max, greedy: n.greedy})
		e.prog.loops++
		for g := n.startGroup; g < n.endGroup; g++ {
			e.add(insn{op: opResetCapture, group: g})
		}
		e.emit(n.kids[0])
		e.add(insn{op: opLoopAgain, target: enter})
		e.prog.insns[enter].target = e.next()
		if simple >= 0 {
			e.prog.insns[simple].target = e.next()
		}
	}
}

// oneElement reports whether n emits one instruction that consumes exactly
// one element: a character, a character set, a bracket or a dot.
func oneElement(n *node) bool {
	switch n.kind {
	case nChar, nBracket, nMatchAny, nMatchAnyExceptLT:
		return true
	case nCharSet:
		return len(n.chars) > 0
	}
	return false
}

// narrowElement reports whether the one element n matches lies below
// U+10000, so under u or v it never consumes a surrogate pair.
func narrowElement(n *node) bool {
	switch n.kind {
	case nChar:
		return n.c < 0x10000
	case nCharSet:
		return slices.Max(n.chars) < 0x10000
	case nBracket:
		ivs := n.cps.ivs
		return !n.invert && (len(ivs) == 0 || ivs[len(ivs)-1].last < 0x10000)
	}
	return false
}

// asciiMembers returns which code points below 128 a bracket over cps
// matches, one bit each.
func asciiMembers(cps cpSet, invert bool) (bits [2]uint64) {
	for c := uint32(0); c < 128; c++ {
		if cps.contains(c) != invert {
			bits[c>>6] |= 1 << (c & 63)
		}
	}
	return bits
}

// emitStringSet emits alternatives trying each string in order.
func (e *emitter) emitStringSet(n *node) {
	if len(n.strs) == 0 {
		e.add(insn{op: opJustFail})
		return
	}
	var jumps []int
	for i, s := range n.strs {
		alt := -1
		if i < len(n.strs)-1 {
			alt = e.add(insn{op: opAlt})
		}
		for _, c := range s {
			e.emitCodePoint(c, n.icase)
		}
		if alt >= 0 {
			jumps = append(jumps, e.add(insn{op: opJump}))
			e.prog.insns[alt].target = e.next()
		}
	}
	for _, j := range jumps {
		e.prog.insns[j].target = e.next()
	}
}
