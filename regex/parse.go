package regex

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// parse.go ports regress 0.12.0's parser (parse.rs) line for line, so a
// pattern psychoscript's syntax check accepts builds the same tree and
// fails with the same message. The pattern arrives as code points, or as
// UTF-16 code units for a legacy pattern; a surrogate is its own value.

// Limits regress enforces.
const (
	maxCaptureGroups = 65535
	maxLoops         = 65535
	maxNestingDepth  = 256
)

// eof is what peek returns past the end of the pattern.
const eof = ^uint32(0)

// parseFlags are the flags that shape a pattern. unicode is the u flag
// only: under v, regress parses with unicodeSets and without unicode.
type parseFlags struct {
	icase, multiline, dotAll, unicode, unicodeSets bool
}

// classType names the \d, \s and \w classes.
type classType uint8

const (
	classDigits classType = iota
	classSpaces
	classWords
)

// classAtomKind names what one bracket class atom holds.
type classAtomKind uint8

const (
	atomCodePoint classAtomKind = iota
	atomClass
	atomRange
)

// classAtom is one atom of a bracket class: a code point, a \d \s \w class,
// or a \p property set.
type classAtom struct {
	kind     classAtomKind
	cp       uint32
	class    classType
	positive bool
	cps      cpSet
	negate   bool
}

// classSet is a v-mode class: code points and strings.
type classSet struct {
	cps  cpSet
	alts [][]uint32
}

// operandKind names a v-mode class operand.
type operandKind uint8

const (
	operandChar operandKind = iota
	operandEscape
	operandClass
	operandStrings
)

// classOperand is one operand of a v-mode class expression.
type classOperand struct {
	kind  operandKind
	cp    uint32
	cps   cpSet
	class classSet
	strs  [][]uint32
}

// strsEqual reports whether a and b hold the same code points.
func strsEqual(a, b []uint32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// strsContain reports whether list holds s.
func strsContain(list [][]uint32, s []uint32) bool {
	for _, o := range list {
		if strsEqual(o, s) {
			return true
		}
	}
	return false
}

// strsKeep returns the strings of list for which keep holds.
func strsKeep(list [][]uint32, keep func([]uint32) bool) [][]uint32 {
	var out [][]uint32
	for _, s := range list {
		if keep(s) {
			out = append(out, s)
		}
	}
	return out
}

// node lowers the class to a Bracket, a StringSet or both.
func (cs classSet) node(icase, negate bool) *node {
	// Close the set under case folding when icase, then build the class.
	cps := cs.cps
	if icase {
		cps = addIcaseCodePoints(cps)
	}
	bracket := &node{kind: nBracket, invert: negate, cps: cps}
	switch {
	case len(cs.alts) == 0:
		return bracket
	case cps.empty():
		return stringSetNode(cs.alts, icase)
	}
	return makeAlt([]*node{stringSetNode(cs.alts, icase), bracket})
}

// stringSetNode builds a StringSet trying longer strings first, keeping
// the order of strings of equal length.
func stringSetNode(alts [][]uint32, icase bool) *node {
	sorted := append([][]uint32(nil), alts...)
	sort.SliceStable(sorted, func(i, j int) bool { return len(sorted[i]) > len(sorted[j]) })
	return &node{kind: nStringSet, strs: sorted, icase: icase}
}

// unionOperand adds operand to the class.
func (cs *classSet) unionOperand(op classOperand) {
	switch op.kind {
	case operandChar:
		cs.cps.addOne(op.cp)
	case operandEscape:
		cs.cps.addSet(op.cps)
	case operandClass:
		cs.cps.addSet(op.class.cps)
		cs.alts = append(cs.alts, op.class.alts...)
	case operandStrings:
		cs.alts = append(cs.alts, op.strs...)
	}
}

// intersectOperand keeps what the class shares with operand.
func (cs *classSet) intersectOperand(op classOperand) {
	single := func(s []uint32) bool { return len(s) == 1 }
	switch op.kind {
	case operandChar:
		c := op.cp
		if cs.cps.contains(c) {
			cs.cps = cpSet{ivs: []interval{{c, c}}}
		} else {
			cs.cps = cpSet{}
		}
		found := false
		for _, a := range cs.alts {
			if len(a) == 1 && a[0] == c {
				found = true
				break
			}
		}
		cs.alts = nil
		if found {
			cs.alts = [][]uint32{{c}}
		}
	case operandEscape:
		cs.cps.intersect(op.cps)
		cs.alts = strsKeep(cs.alts, func(a []uint32) bool { return single(a) && op.cps.contains(a[0]) })
	case operandClass:
		var retained cpSet
		for _, a := range op.class.alts {
			if single(a) && cs.cps.contains(a[0]) {
				retained.addOne(a[0])
			}
		}
		retainedAlts := strsKeep(cs.alts, func(a []uint32) bool { return single(a) && op.class.cps.contains(a[0]) })
		cs.cps.intersect(op.class.cps)
		cs.cps.addSet(retained)
		cs.alts = strsKeep(cs.alts, func(a []uint32) bool { return strsContain(op.class.alts, a) })
		cs.alts = append(cs.alts, retainedAlts...)
	case operandStrings:
		var retained cpSet
		for _, a := range op.strs {
			if single(a) && cs.cps.contains(a[0]) {
				retained.addOne(a[0])
			}
		}
		cs.cps = retained
		cs.alts = strsKeep(cs.alts, func(a []uint32) bool { return strsContain(op.strs, a) })
	}
}

// subtractOperand removes operand from the class.
func (cs *classSet) subtractOperand(op classOperand) {
	single := func(s []uint32) bool { return len(s) == 1 }
	switch op.kind {
	case operandChar:
		cs.cps.remove(cpSet{ivs: []interval{{op.cp, op.cp}}})
		cs.alts = strsKeep(cs.alts, func(a []uint32) bool { return !strsEqual(a, []uint32{op.cp}) })
	case operandEscape:
		cs.cps.remove(op.cps)
		cs.alts = strsKeep(cs.alts, func(a []uint32) bool { return !(single(a) && op.cps.contains(a[0])) })
	case operandClass:
		var removed cpSet
		for _, a := range op.class.alts {
			if single(a) && cs.cps.contains(a[0]) {
				removed.addOne(a[0])
			}
		}
		altsRemoved := strsKeep(cs.alts, func(a []uint32) bool { return single(a) && op.class.cps.contains(a[0]) })
		cs.cps.remove(removed)
		cs.cps.remove(op.class.cps)
		cs.alts = strsKeep(cs.alts, func(a []uint32) bool {
			return !strsContain(altsRemoved, a) && !strsContain(op.class.alts, a)
		})
	case operandStrings:
		var removed cpSet
		for _, a := range op.strs {
			if single(a) && cs.cps.contains(a[0]) {
				removed.addOne(a[0])
			}
		}
		cs.cps.remove(removed)
		cs.alts = strsKeep(cs.alts, func(a []uint32) bool { return !strsContain(op.strs, a) })
	}
}

// Character classes.
var (
	digitChars = cpSet{ivs: []interval{{'0', '9'}}}
	wordChars  = cpSet{ivs: []interval{{'0', '9'}, {'A', 'Z'}, {'_', '_'}, {'a', 'z'}}}
	spaceChars = cpSetFromPairs([]uint32{
		0x9, 0xD, 0x20, 0x20, 0xA0, 0xA0, 0x1680, 0x1680, 0x2000, 0x200A,
		0x2028, 0x2029, 0x202F, 0x202F, 0x205F, 0x205F, 0x3000, 0x3000, 0xFEFF, 0xFEFF,
	})
)

// classPositive returns the code points of a \d, \s or \w class.
func classPositive(ct classType) cpSet {
	switch ct {
	case classDigits:
		return digitChars.clone()
	case classWords:
		return wordChars.clone()
	}
	return spaceChars.clone()
}

// classCodePoints returns a class's code points, or their complement.
func classCodePoints(ct classType, positive bool) cpSet {
	cps := classPositive(ct)
	if positive {
		return cps
	}
	return cps.inverted()
}

// bracketClass builds the Bracket for an escape such as \d or \W.
func bracketClass(ct classType, positive, icase bool) *node {
	cps := classPositive(ct)
	if icase {
		cps = addIcaseCodePoints(cps)
	}
	if !positive {
		cps = cps.inverted()
	}
	return &node{kind: nBracket, cps: cps}
}

// addClassAtom adds a bracket atom to cps.
func addClassAtom(cps *cpSet, a classAtom) {
	switch a.kind {
	case atomCodePoint:
		cps.addOne(a.cp)
	case atomClass:
		cps.addSet(classCodePoints(a.class, a.positive))
	case atomRange:
		if a.negate {
			cps.addSet(a.cps.inverted())
		} else {
			cps.addSet(a.cps)
		}
	}
}

// altPath locates a named group by the alternative it sits in at each
// depth, to tell duplicate names that can both participate.
type altPath [][2]int

// conflictsWith reports whether two groups lie on one alternative path.
func (p altPath) conflictsWith(o altPath) bool {
	n := min(len(p), len(o))
	for i := 0; i < n; i++ {
		if p[i] != o[i] {
			return false
		}
	}
	return true
}

// parser holds the state of one parse.
type parser struct {
	in            []uint32
	pos           int
	flags         parseFlags
	loopCount     int
	groupCount    int
	groupCountMax int
	namedGroups   map[string][]int
	hasLookbehind bool
	depth         int
}

// parseError is a pattern regress rejects, with its message.
func parseError(text string) error { return errors.New(text) }

// parsePattern parses in under flags into the tree the emitter lowers.
func parsePattern(in []uint32, flags parseFlags) (*node, error) {
	p := &parser{in: in, flags: flags, namedGroups: map[string][]int{}}
	return p.parse()
}

func (p *parser) peek() uint32 {
	if p.pos < len(p.in) {
		return p.in[p.pos]
	}
	return eof
}

func (p *parser) next() uint32 {
	c := p.peek()
	if c != eof {
		p.pos++
	}
	return c
}

func (p *parser) tryConsume(c uint32) bool {
	if p.peek() == c {
		p.pos++
		return true
	}
	return false
}

func (p *parser) tryConsumeStr(s string) bool {
	if p.pos+len(s) > len(p.in) {
		return false
	}
	for i := 0; i < len(s); i++ {
		if p.in[p.pos+i] != uint32(s[i]) {
			return false
		}
	}
	p.pos += len(s)
	return true
}

// charNode matches c, or under i every code point of its fold class.
func (p *parser) charNode(c uint32) *node {
	if !p.flags.icase {
		return &node{kind: nChar, c: c}
	}
	class := expandCodePoint(c, true, p.flags.unicode)
	if len(class) == 1 {
		return &node{kind: nChar, c: class[0]}
	}
	return &node{kind: nCharSet, chars: class}
}

func isASCIIAlpha(c uint32) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

func isASCIIDigit(c uint32) bool { return c >= '0' && c <= '9' }

// hexDigit returns c's value as a hex digit.
func hexDigit(c uint32) (uint32, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// isChar reports whether c is a Unicode scalar value, as char::from_u32.
func isChar(c uint32) bool { return c <= codePointMax && (c < 0xD800 || c > 0xDFFF) }

// parseRustHex parses s as Rust's from_str_radix(s, 16) does for an
// unsigned type of bits: one optional '+', then at least one hex digit.
func parseRustHex(s string, bits int) (uint64, bool) {
	s = strings.TrimPrefix(s, "+")
	if s == "" || strings.ContainsAny(s, "+-") {
		return 0, false
	}
	v, err := strconv.ParseUint(s, 16, bits)
	return v, err == nil
}

func (p *parser) parse() (*node, error) {
	// Index the groups, parse the body, reject trailing input, and orient lookbehinds.
	if err := p.parseCaptureGroups(); err != nil {
		return nil, err
	}
	body, err := p.consumeDisjunction()
	if err != nil {
		return nil, err
	}
	switch c := p.peek(); {
	case c == ')':
		return nil, parseError("Unbalanced parenthesis")
	case c != eof:
		if isChar(c) {
			return nil, parseError("Unexpected char: " + string(rune(c)))
		}
		return nil, parseError(fmt.Sprintf("Unexpected char: \\u%04X", c))
	}
	root := makeCat([]*node{body, {kind: nGoal}})
	if p.hasLookbehind {
		reverseLookbehindCats(root, false)
	}
	return root, nil
}

func (p *parser) consumeDisjunction() (*node, error) {
	// Bound the nesting, then parse the alternatives.
	p.depth++
	if p.depth > maxNestingDepth {
		return nil, parseError("Regular expression is too deeply nested")
	}
	t, err := p.consumeTerm()
	if err != nil {
		return nil, err
	}
	terms := []*node{t}
	for p.tryConsume('|') {
		t, err := p.consumeTerm()
		if err != nil {
			return nil, err
		}
		terms = append(terms, t)
	}
	p.depth--
	return makeAlt(terms), nil
}

func (p *parser) consumeTerm() (*node, error) {
	var result []*node
	for {
		startGroup := p.groupCount
		startOffset := len(result)
		quantifierAllowed := true
		c := p.peek()
		if c == eof {
			return makeCat(result), nil
		}
		switch {
		case c == ')' || c == '|':
			return makeCat(result), nil
		case c == '^':
			p.pos++
			result = append(result, &node{kind: nStartOfLine, multiline: p.flags.multiline})
			quantifierAllowed = false
		case c == '$':
			p.pos++
			result = append(result, &node{kind: nEndOfLine, multiline: p.flags.multiline})
			quantifierAllowed = false
		case c == '\\':
			p.pos++
			ec := p.peek()
			if ec == eof {
				return nil, parseError("Incomplete escape")
			}
			switch {
			case ec == 'b' || ec == 'B':
				p.pos++
				result = append(result, &node{kind: nWordBoundary, invert: ec == 'B',
					unicodeIcase: p.flags.unicode && p.flags.icase})
			case ec == 'c' && !p.flags.unicode:
				p.pos++
				if isASCIIAlpha(p.peek()) {
					result = append(result, p.charNode(p.next()%32))
				} else {
					startOffset++
					result = append(result, p.charNode('\\'), p.charNode('c'))
				}
			default:
				n, err := p.consumeAtomEscape()
				if err != nil {
					return nil, err
				}
				result = append(result, n)
			}
		case c == '.':
			p.pos++
			if p.flags.dotAll {
				result = append(result, &node{kind: nMatchAny})
			} else {
				result = append(result, &node{kind: nMatchAnyExceptLT})
			}
		case c == '(':
			n, allowed, err := p.consumeGroup()
			if err != nil {
				return nil, err
			}
			quantifierAllowed = allowed
			result = append(result, n)
		case c == '[' && p.flags.unicodeSets:
			p.pos++
			negate := p.tryConsume('^')
			cs, err := p.consumeClassSetExpression(negate)
			if err != nil {
				return nil, err
			}
			result = append(result, cs.node(p.flags.icase, negate))
		case c == '[':
			n, err := p.consumeBracket()
			if err != nil {
				return nil, err
			}
			result = append(result, n)
		case c == '{' && !p.flags.unicode:
			if _, ok := p.tryConsumeBracedQuantifier(); ok {
				return nil, parseError("Invalid braced quantifier")
			}
			p.pos++
			result = append(result, p.charNode(c))
		case p.flags.unicode && (c == '*' || c == '+' || c == '?' || c == ']' || c == '{' || c == '}'):
			return nil, parseError("Invalid atom character")
		case c == '*' || c == '+' || c == '?':
			return nil, parseError("Invalid atom character")
		default:
			p.pos++
			result = append(result, p.charNode(c))
		}

		// Apply a following quantifier to the atom just parsed.
		q, ok, err := p.tryConsumeQuantifier()
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if !quantifierAllowed {
			return nil, parseError("Quantifier not allowed here")
		}
		if q.max >= 0 && q.min > q.max {
			return nil, parseError("Invalid quantifier")
		}
		quantifee := append([]*node(nil), result[startOffset:]...)
		result = result[:startOffset]
		if p.loopCount >= maxLoops {
			return nil, parseError("Loop count limit exceeded")
		}
		p.loopCount++
		result = append(result, &node{kind: nLoop, kids: []*node{makeCat(quantifee)},
			min: q.min, max: q.max, greedy: q.greedy, startGroup: startGroup, endGroup: p.groupCount})
	}
}

// consumeGroup parses a group from its '(' through its ')', and reports
// whether a quantifier may follow it.
func (p *parser) consumeGroup() (*node, bool, error) {
	// Parse the group by its opener; only some may take a quantifier.
	var (
		n       *node
		err     error
		allowed = true
	)
	switch {
	case p.tryConsumeStr("(?="):
		allowed = !p.flags.unicode
		n, err = p.consumeLookaround(false, false)
	case p.tryConsumeStr("(?!"):
		allowed = !p.flags.unicode
		n, err = p.consumeLookaround(true, false)
	case p.tryConsumeStr("(?<="):
		allowed = false
		p.hasLookbehind = true
		n, err = p.consumeLookaround(false, true)
	case p.tryConsumeStr("(?<!"):
		allowed = false
		p.hasLookbehind = true
		n, err = p.consumeLookaround(true, true)
	case p.tryConsumeStr("(?:"):
		n, err = p.consumeDisjunction()
	default:
		var ok bool
		n, ok, err = p.tryConsumeModifierGroup()
		if err != nil || ok {
			break
		}
		p.pos++
		group := p.groupCount
		if p.groupCount >= maxCaptureGroups {
			return nil, false, parseError("Capture group count limit exceeded")
		}
		p.groupCount++
		var name string
		hasName := false
		if p.tryConsume('?') {
			name, hasName = p.tryConsumeGroupName()
			if !hasName {
				return nil, false, parseError("Invalid token at named capture group identifier")
			}
		}
		var contents *node
		contents, err = p.consumeDisjunction()
		if err == nil {
			n = &node{kind: nCapture, group: group, kids: []*node{contents}, name: name, hasName: hasName}
		}
	}
	if err != nil {
		return nil, false, err
	}
	if !p.tryConsume(')') {
		return nil, false, parseError("Unbalanced parenthesis")
	}
	return n, allowed, nil
}

// tryConsumeModifierGroup parses (?ims-ims:...), returning ok false and
// consuming nothing when the input is not one.
func (p *parser) tryConsumeModifierGroup() (*node, bool, error) {
	// Look ahead for "(?" followed by a modifier.
	cur := p.pos
	at := func() uint32 {
		if cur < len(p.in) {
			cur++
			return p.in[cur-1]
		}
		return eof
	}
	if at() != '(' || at() != '?' {
		return nil, false, nil
	}
	c := at()
	if c == eof || c == '<' {
		return nil, false, nil
	}
	var (
		seenHyphen, sawFlag  bool
		icase, multi, dotAll *bool
		valTrue, valFalse    = true, false
	)
	invalid := parseError("Invalid group modifier")
	for {
		switch c {
		case 'i', 'm', 's':
			target := &icase
			if c == 'm' {
				target = &multi
			} else if c == 's' {
				target = &dotAll
			}
			if *target != nil {
				return nil, false, invalid
			}
			if seenHyphen {
				*target = &valFalse
			} else {
				*target = &valTrue
			}
			sawFlag = true
		case '-':
			if seenHyphen {
				return nil, false, invalid
			}
			seenHyphen = true
		case ':':
			if !sawFlag {
				return nil, false, invalid
			}
			p.pos = cur
			saved := p.flags
			if icase != nil {
				p.flags.icase = *icase
			}
			if multi != nil {
				p.flags.multiline = *multi
			}
			if dotAll != nil {
				p.flags.dotAll = *dotAll
			}
			n, err := p.consumeDisjunction()
			p.flags = saved
			if err != nil {
				return nil, false, err
			}
			return n, true, nil
		default:
			return nil, false, invalid
		}
		if c = at(); c == eof {
			return nil, false, invalid
		}
	}
}

func (p *parser) consumeBracket() (*node, error) {
	p.pos++
	invert := p.tryConsume('^')
	var cps cpSet
	for {
		switch p.peek() {
		case eof:
			return nil, parseError("Unbalanced bracket")
		case ']':
			p.pos++
			if p.flags.icase {
				cps = addIcaseCodePoints(cps)
			}
			return &node{kind: nBracket, invert: invert, cps: cps}, nil
		}
		first, ok, err := p.tryConsumeBracketAtom()
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if !p.tryConsume('-') {
			addClassAtom(&cps, first)
			continue
		}
		second, ok, err := p.tryConsumeBracketAtom()
		if err != nil {
			return nil, err
		}
		if !ok {
			addClassAtom(&cps, first)
			addClassAtom(&cps, classAtom{kind: atomCodePoint, cp: '-'})
			continue
		}
		if first.kind == atomCodePoint && second.kind == atomCodePoint {
			if first.cp > second.cp {
				return nil, parseError("Range values reversed, start char code is greater than end char code.")
			}
			cps.add(interval{first.cp, second.cp})
			continue
		}
		if p.flags.unicode {
			return nil, parseError("Invalid character range")
		}
		addClassAtom(&cps, first)
		addClassAtom(&cps, classAtom{kind: atomCodePoint, cp: '-'})
		addClassAtom(&cps, second)
	}
}

func (p *parser) tryConsumeBracketAtom() (classAtom, bool, error) {
	// Stop at the class end, and take an unescaped character as is.
	c := p.peek()
	if c == eof || c == ']' {
		return classAtom{}, false, nil
	}
	if c != '\\' {
		p.pos++
		return classAtom{kind: atomCodePoint, cp: c}, true, nil
	}

	// Read the escaped character.
	p.pos++
	ec := p.peek()
	if ec == eof {
		return classAtom{}, false, parseError("Unterminated escape")
	}

	// Decode a class escape, else a character escape.
	cp := func(v uint32) (classAtom, bool, error) { return classAtom{kind: atomCodePoint, cp: v}, true, nil }
	class := func(ct classType, positive bool) (classAtom, bool, error) {
		p.pos++
		return classAtom{kind: atomClass, class: ct, positive: positive}, true, nil
	}
	switch {
	case ec == 'b':
		p.pos++
		return cp(0x08)
	case ec == '-' && p.flags.unicode:
		p.pos++
		return cp('-')
	case ec == 'c' && !p.flags.unicode:
		save := p.pos
		p.pos++
		switch n := p.peek(); {
		case isASCIIDigit(n) || n == '_':
			p.pos++
			return cp(n & 0x1F)
		case isASCIIAlpha(n):
			p.pos++
			return cp(n % 32)
		}
		p.pos = save
		return cp('\\')
	case ec == 'd':
		return class(classDigits, true)
	case ec == 'D':
		return class(classDigits, false)
	case ec == 's':
		return class(classSpaces, true)
	case ec == 'S':
		return class(classSpaces, false)
	case ec == 'w':
		return class(classWords, true)
	case ec == 'W':
		return class(classWords, false)
	case (ec == 'p' || ec == 'P') && p.flags.unicode:
		p.pos++
		pe, err := p.tryConsumePropertyEscape()
		if err != nil {
			return classAtom{}, false, err
		}
		if pe.isSet {
			return classAtom{}, false, parseError("Invalid property escape")
		}
		return classAtom{kind: atomRange, cps: pe.cps, negate: ec == 'P'}, true, nil
	}
	v, err := p.consumeCharacterEscape()
	if err != nil {
		return classAtom{}, false, err
	}
	return cp(v)
}

func (p *parser) consumeClassSetExpression(inNegated bool) (classSet, error) {
	// Accumulate the set and name its structural errors.
	var result classSet
	unbalanced := parseError("Unbalanced class set bracket")
	invalidRange := parseError("Invalid class set range")

	// Read the first operand.
	switch p.peek() {
	case ']':
		p.pos++
		return result, nil
	case eof:
		return result, unbalanced
	}
	first, err := p.consumeClassSetOperand(inNegated)
	if err != nil {
		return result, err
	}

	// The token after it picks union, intersection or subtraction.
	const (
		union = iota
		intersection
		subtraction
	)
	op := union
	switch p.peek() {
	case ']':
		p.pos++
		result.unionOperand(first)
		return result, nil
	case '&':
		p.pos++
		if p.peek() == '&' {
			p.pos++
			result.unionOperand(first)
			op = intersection
		} else {
			// A lone '&' after the first operand drops that operand.
			result.cps.addOne('&')
		}
	case '-':
		p.pos++
		if p.peek() == '-' {
			p.pos++
			result.unionOperand(first)
			op = subtraction
		} else {
			if first.kind != operandChar {
				return result, invalidRange
			}
			last, err := p.consumeClassSetOperand(inNegated)
			if err != nil {
				return result, err
			}
			if last.kind != operandChar || first.cp > last.cp {
				return result, invalidRange
			}
			result.cps.add(interval{first.cp, last.cp})
		}
	case eof:
		return result, unbalanced
	default:
		result.unionOperand(first)
	}

	// Combine operands with the set's one operator until the class closes.
	switch op {
	case union:
		for {
			switch p.peek() {
			case ']':
				p.pos++
				return result, nil
			case eof:
				return result, unbalanced
			}
			operand, err := p.consumeClassSetOperand(inNegated)
			if err != nil {
				return result, err
			}
			if !p.tryConsume('-') {
				result.unionOperand(operand)
				continue
			}
			if operand.kind != operandChar {
				return result, invalidRange
			}
			last, err := p.consumeClassSetOperand(inNegated)
			if err != nil {
				return result, err
			}
			if last.kind != operandChar || operand.cp > last.cp {
				return result, invalidRange
			}
			result.cps.add(interval{operand.cp, last.cp})
		}
	case intersection, subtraction:
		sep := uint32('&')
		unexpected := "Unexpected character in class set intersection"
		if op == subtraction {
			sep = '-'
			unexpected = "Unexpected character in class set subtraction"
		}
		for {
			operand, err := p.consumeClassSetOperand(inNegated)
			if err != nil {
				return result, err
			}
			if op == intersection {
				result.intersectOperand(operand)
			} else {
				result.subtractOperand(operand)
			}
			switch p.next() {
			case ']':
				return result, nil
			case sep:
			case eof:
				return result, unbalanced
			default:
				return result, parseError(unexpected)
			}
			if p.next() != sep {
				return result, unbalanced
			}
		}
	}
	return result, nil
}

func (p *parser) consumeClassSetOperand(inNegated bool) (classOperand, error) {
	// Parse a nested class, an escape, or a character.
	c := p.peek()
	switch c {
	case eof:
		return classOperand{}, parseError("Empty class set operand")
	case '[':
		p.depth++
		if p.depth > maxNestingDepth {
			return classOperand{}, parseError("Regular expression is too deeply nested")
		}
		p.pos++
		negate := p.tryConsume('^')
		cs, err := p.consumeClassSetExpression(negate)
		if err != nil {
			return classOperand{}, err
		}
		if negate {
			cs.cps = cs.cps.inverted()
		}
		p.depth--
		return classOperand{kind: operandClass, class: cs}, nil
	case '\\':
	default:
		v, err := p.consumeClassSetCharacter()
		return classOperand{kind: operandChar, cp: v}, err
	}

	// An escape.
	p.pos++
	ec := p.peek()
	escape := func(cps cpSet) (classOperand, error) {
		p.pos++
		return classOperand{kind: operandEscape, cps: cps}, nil
	}
	switch {
	case ec == eof:
		return classOperand{}, parseError("Incomplete class set escape")
	case ec == 'q':
		p.pos++
		if !p.tryConsume('{') {
			return classOperand{}, parseError("Invalid class set escape: expected {")
		}
		var alts [][]uint32
		var alt []uint32
		for {
			switch p.peek() {
			case '}':
				p.pos++
				if len(alt) > 0 {
					alts = append(alts, alt)
				}
				return classOperand{kind: operandStrings, strs: alts}, nil
			case '|':
				p.pos++
				if len(alt) > 0 {
					alts = append(alts, alt)
					alt = nil
				}
			case eof:
				return classOperand{}, parseError("Unbalanced class set string disjunction")
			default:
				v, err := p.consumeClassSetCharacter()
				if err != nil {
					return classOperand{}, err
				}
				alt = append(alt, v)
			}
		}
	case ec == 'd':
		return escape(classCodePoints(classDigits, true))
	case ec == 'D':
		return escape(classCodePoints(classDigits, false))
	case ec == 's':
		return escape(classCodePoints(classSpaces, true))
	case ec == 'S':
		return escape(classCodePoints(classSpaces, false))
	case ec == 'w':
		return escape(classCodePoints(classWords, true))
	case ec == 'W':
		return escape(classCodePoints(classWords, false))
	case ec == 'p' || ec == 'P':
		p.pos++
		pe, err := p.tryConsumePropertyEscape()
		if err != nil {
			return classOperand{}, err
		}
		switch {
		case !pe.isSet && ec == 'P':
			return classOperand{kind: operandEscape, cps: pe.cps.inverted()}, nil
		case !pe.isSet:
			return classOperand{kind: operandEscape, cps: pe.cps}, nil
		case inNegated || ec == 'P':
			return classOperand{}, parseError("Invalid character escape")
		}
		return classOperand{kind: operandStrings, strs: append([][]uint32(nil), pe.strings...)}, nil
	case ec == 'b' || isClassSetReservedPunctuator(ec):
		p.pos++
		return classOperand{kind: operandChar, cp: ec}, nil
	}
	v, err := p.consumeCharacterEscape()
	return classOperand{kind: operandChar, cp: v}, err
}

func (p *parser) consumeClassSetCharacter() (uint32, error) {
	c := p.next()
	switch c {
	case eof:
		return 0, parseError("Incomplete class set character")
	case '\\':
		ec := p.peek()
		if ec == eof {
			return 0, parseError("Incomplete class set escape")
		}
		if ec == 'b' || isClassSetReservedPunctuator(ec) {
			p.pos++
			return ec, nil
		}
		return p.consumeCharacterEscape()
	case '(', ')', '{', '}', '/', '-', '|':
		return 0, parseError("Invalid class set character")
	}
	if isClassSetReservedDoublePunctuator(c) {
		if n := p.peek(); n != eof && isClassSetReservedDoublePunctuator(n) {
			return 0, parseError("Invalid class set character")
		}
	}
	return c, nil
}

func isClassSetReservedPunctuator(c uint32) bool {
	return strings.ContainsRune("&-!#%,:;<=>@`~", rune(c)) && c < 0x80
}

func isClassSetReservedDoublePunctuator(c uint32) bool {
	return strings.ContainsRune("&!#$%*+,.:;<=>?@^`~", rune(c)) && c < 0x80
}

// quantifier is a parsed repetition; max < 0 is unbounded.
type quantifier struct {
	min, max int
	greedy   bool
}

func (p *parser) tryConsumeQuantifier() (quantifier, bool, error) {
	var q quantifier
	switch p.peek() {
	case '+':
		p.pos++
		q = quantifier{min: 1, max: -1}
	case '*':
		p.pos++
		q = quantifier{min: 0, max: -1}
	case '?':
		p.pos++
		q = quantifier{min: 0, max: 1}
	case '{':
		bq, ok := p.tryConsumeBracedQuantifier()
		if !ok {
			if p.flags.unicode {
				return q, false, parseError("Invalid quantifier")
			}
			return q, false, nil
		}
		q = bq
	default:
		return q, false, nil
	}
	q.greedy = !p.tryConsume('?')
	return q, true, nil
}

func (p *parser) tryConsumeBracedQuantifier() (quantifier, bool) {
	// Read {n}, {n,}, or {n,m}, restoring the input when it is not one.
	pre := p.pos
	p.pos++
	lo, ok := p.tryConsumeDecimal()
	if !ok {
		p.pos = pre
		return quantifier{}, false
	}
	q := quantifier{min: lo, max: lo}
	if p.tryConsume(',') {
		hi, ok := p.tryConsumeDecimal()
		if ok {
			q.max = hi
		} else {
			q.max = -1
		}
	}
	if !p.tryConsume('}') {
		p.pos = pre
		return quantifier{}, false
	}
	return q, true
}

// maxDecimal saturates decimal literals, as usize arithmetic does in
// regress, at a bound no loop reaches.
const maxDecimal = 1<<62 - 1

func (p *parser) tryConsumeDecimal() (int, bool) {
	result, count := 0, 0
	for isASCIIDigit(p.peek()) {
		d := int(p.next() - '0')
		if result > (maxDecimal-d)/10 {
			result = maxDecimal
		} else {
			result = result*10 + d
		}
		count++
	}
	return result, count > 0
}

func (p *parser) consumeLookaround(negate, backwards bool) (*node, error) {
	start := p.groupCount
	contents, err := p.consumeDisjunction()
	if err != nil {
		return nil, err
	}
	return &node{kind: nLookaround, negate: negate, backwards: backwards,
		startGroup: start, endGroup: p.groupCount, kids: []*node{contents}}, nil
}

func (p *parser) consumeCharacterEscape() (uint32, error) {
	c := p.next()
	invalid := parseError("Invalid character escape")
	switch {
	case c == 'f':
		return 0xC, nil
	case c == 'n':
		return 0xA, nil
	case c == 'r':
		return 0xD, nil
	case c == 't':
		return 0x9, nil
	case c == 'v':
		return 0xB, nil
	case c == 'c':
		if n := p.next(); isASCIIAlpha(n) {
			return n % 32, nil
		}
		return 0, invalid
	case c == '0' && !isASCIIDigit(p.peek()):
		return 0, nil
	case c == 'x':
		orig := p.pos
		x1, ok1 := hexDigit(p.next())
		x2, ok2 := hexDigit(p.next())
		switch {
		case ok1 && ok2:
			return x1*16 + x2, nil
		case !p.flags.unicode:
			p.pos = orig
			return c, nil
		}
		return 0, invalid
	case c == 'u':
		if v, ok := p.tryEscapeUnicodeSequence(); ok {
			return v, nil
		}
		if !p.flags.unicode {
			return c, nil
		}
		return 0, parseError("Invalid unicode escape")
	case c >= '0' && c <= '7' && !p.flags.unicode:
		c1 := p.peek()
		if c1 == eof {
			return c - '0', nil
		}
		switch {
		case c == '0' && (c1 == '8' || c1 == '9'):
			return 0, nil
		case c1 < '0' || c1 > '7':
			return c - '0', nil
		case c >= '4':
			p.pos++
			return (c-'0')*8 + c1 - '0', nil
		}
		p.pos++
		if c2 := p.peek(); c2 >= '0' && c2 <= '7' {
			p.pos++
			return (c-'0')*64 + (c1-'0')*8 + c2 - '0', nil
		}
		return (c-'0')*8 + c1 - '0', nil
	case c < 0x80 && strings.ContainsRune(`^$\.*+?()[]{}|/`, rune(c)):
		return c, nil
	case !p.flags.unicode:
		return c, nil
	}
	return 0, invalid
}

func (p *parser) consumeAtomEscape() (*node, error) {
	// Decode a class, property, backreference, or character escape.
	c := p.peek()
	if c == eof {
		return nil, parseError("Incomplete escape")
	}
	switch {
	case c == 'd' || c == 'D':
		p.pos++
		return bracketClass(classDigits, c == 'd', p.flags.icase), nil
	case c == 's' || c == 'S':
		p.pos++
		return bracketClass(classSpaces, c == 's', p.flags.icase), nil
	case c == 'w' || c == 'W':
		p.pos++
		return bracketClass(classWords, c == 'w', p.flags.icase), nil
	case (c == 'p' || c == 'P') && (p.flags.unicode || p.flags.unicodeSets):
		p.pos++
		negate := c == 'P'
		pe, err := p.tryConsumePropertyEscape()
		if err != nil {
			return nil, err
		}
		if pe.isSet {
			if negate {
				return nil, parseError("Invalid character escape")
			}
			return &node{kind: nStringSet, strs: append([][]uint32(nil), pe.strings...), icase: p.flags.icase}, nil
		}
		if p.flags.icase {
			cps := pe.cps
			if negate {
				cps = cps.inverted()
			}
			return &node{kind: nBracket, cps: addIcaseCodePoints(cps)}, nil
		}
		return &node{kind: nBracket, invert: negate, cps: pe.cps}, nil
	case c >= '1' && c <= '9':
		save := p.pos
		group, _ := p.tryConsumeDecimal()
		if group <= p.groupCountMax {
			return &node{kind: nBackRef, group: group, icase: p.flags.icase}, nil
		}
		if p.flags.unicode {
			return nil, parseError("Invalid character escape")
		}
		p.pos = save
		v, err := p.consumeCharacterEscape()
		if err != nil {
			return nil, err
		}
		return p.charNode(v), nil
	case c == 'k' && (p.flags.unicode || len(p.namedGroups) > 0):
		p.pos++
		name, ok := p.tryConsumeGroupName()
		if !ok {
			return nil, parseError("Invalid named backreference syntax")
		}
		indices, ok := p.namedGroups[name]
		if !ok {
			return nil, parseError("Backreference to invalid named capture group: " + name)
		}
		refs := make([]*node, len(indices))
		for i, idx := range indices {
			refs[i] = &node{kind: nBackRef, group: idx + 1, icase: p.flags.icase}
		}
		return makeAlt(refs), nil
	case c == 'k':
		p.pos++
		return p.charNode(c), nil
	}
	v, err := p.consumeCharacterEscape()
	if err != nil {
		return nil, err
	}
	return p.charNode(v), nil
}

// tryEscapeUnicodeSequence reads the body of \u: {hex} or four hex digits,
// joining an escaped surrogate pair. It returns ok false with the input
// restored when the body is malformed.
func (p *parser) tryEscapeUnicodeSequence() (uint32, bool) {
	// Read a braced code point.
	orig := p.pos
	if p.tryConsume('{') {
		var s strings.Builder
		for {
			c := p.next()
			if c == '}' {
				break
			}
			if c == eof || !isChar(c) {
				p.pos = orig
				return 0, false
			}
			s.WriteRune(rune(c))
		}
		v, ok := parseRustHex(s.String(), 32)
		if !ok || v > codePointMax {
			p.pos = orig
			return 0, false
		}
		return uint32(v), true
	}

	// Read four hex digits, pairing a lead surrogate with a following \u trail.
	read4 := func() (uint64, bool) {
		var s strings.Builder
		for i := 0; i < 4; i++ {
			c := p.next()
			if c == eof || !isChar(c) {
				return 0, false
			}
			s.WriteRune(rune(c))
		}
		return parseRustHex(s.String(), 16)
	}
	u, ok := read4()
	if !ok {
		p.pos = orig
		return 0, false
	}
	if u < 0xD800 || u > 0xDBFF {
		return uint32(u), true
	}
	if !p.tryConsumeStr(`\u`) {
		return uint32(u), true
	}

	// A failed trail leaves the input after its \u, as regress does.
	orig = p.pos
	if uu, ok := read4(); ok && uu >= 0xDC00 && uu <= 0xDFFF {
		return 0x10000 + (uint32(u)-0xD800)<<10 + uint32(uu) - 0xDC00, true
	}
	p.pos = orig
	return uint32(u), true
}

// tryConsumeGroupName reads <name>, returning ok false and restoring the
// input after '<' when the name is malformed.
func (p *parser) tryConsumeGroupName() (string, bool) {
	// Open the name and define its readers.
	if !p.tryConsume('<') {
		return "", false
	}
	orig := p.pos
	fail := func() (string, bool) {
		p.pos = orig
		return "", false
	}
	read := func() (uint32, bool) {
		c := p.next()
		if c == eof || !isChar(c) {
			return 0, false
		}
		if c == '\\' && p.tryConsume('u') {
			v, ok := p.tryEscapeUnicodeSequence()
			if !ok || !isChar(v) {
				return 0, false
			}
			c = v
		}
		return c, true
	}

	// Read an identifier start, then identifier parts up to the '>'.
	var name strings.Builder
	c, ok := read()
	if !ok || !(idStart().contains(c) || c == '$' || c == '_') {
		return fail()
	}
	name.WriteRune(rune(c))
	for {
		c, ok := read()
		if !ok {
			return fail()
		}
		if c == '>' {
			return name.String(), true
		}
		if !(idContinue().contains(c) || c == '$' || c == '_' || c == 0x200C || c == 0x200D) {
			return fail()
		}
		name.WriteRune(rune(c))
	}
}

// Identifier code point sets for group names, built on the first group name
// rather than at package init, which every program importing the engine
// would pay for (0.3 ms and 150 kB) whether or not it names a group.
var (
	idStart    = sync.OnceValue(stdIDStart)
	idContinue = sync.OnceValue(func() cpSet {
		s, _ := stdBinary("ID_Continue")
		return s
	})
)

// parseCaptureGroups prescans the pattern for its capture count and named
// groups, rejecting a name two groups share on one alternative path.
func (p *parser) parseCaptureGroups() error {
	// Scan the whole pattern for named groups, restoring the input afterwards.
	orig := p.pos
	defer func() { p.pos = orig }()
	parenDepth := 0
	altIndices := map[int]int{0: 0}
	locations := map[string][]altPath{}
	var names []string
	for {
		c := p.next()
		switch {
		case c == eof:
			for _, name := range names {
				paths := locations[name]
				for i := range paths {
					for j := i + 1; j < len(paths); j++ {
						if paths[i].conflictsWith(paths[j]) {
							return parseError("Duplicate capture group name")
						}
					}
				}
			}
			return nil
		case c == '\\':
			p.next()
		case c == '[' && p.flags.unicodeSets:
			depth := 1
		nested:
			for {
				switch p.next() {
				case '\\':
					p.next()
				case '[':
					depth++
				case ']':
					depth--
					if depth == 0 {
						break nested
					}
				case eof:
					break nested
				}
			}
		case c == '[':
		flat:
			for {
				switch p.next() {
				case '\\':
					p.next()
				case ']', eof:
					break flat
				}
			}
		case c == '(':
			capturing := true
			var name string
			hasName := false
			if p.tryConsume('?') {
				name, hasName = p.tryConsumeGroupName()
				capturing = hasName
			}
			if hasName {
				var path altPath
				for d := 0; d <= parenDepth; d++ {
					path = append(path, [2]int{d, altIndices[d]})
				}
				if _, seen := locations[name]; !seen {
					names = append(names, name)
				}
				locations[name] = append(locations[name], path)
				p.namedGroups[name] = append(p.namedGroups[name], p.groupCountMax)
			}
			if capturing {
				p.groupCountMax = min(p.groupCountMax+1, maxCaptureGroups)
			}
			parenDepth++
			altIndices[parenDepth] = 0
		case c == ')':
			if parenDepth > 0 {
				delete(altIndices, parenDepth)
				parenDepth--
			}
		case c == '|':
			altIndices[parenDepth]++
		}
	}
}

// tryConsumePropertyEscape reads the {...} body of \p or \P.
func (p *parser) tryConsumePropertyEscape() (propertyEscape, error) {
	// Read name=value or a lone name up to '}' and look it up.
	if !p.tryConsume('{') {
		return propertyEscape{}, parseError("Invalid character at property escape start")
	}
	var buf strings.Builder
	name, hasName := "", false
	for {
		c := p.peek()
		if c == eof || !isChar(c) {
			break
		}
		if c == '}' {
			p.pos++
			if pe, ok := lookupProperty(buf.String(), name, hasName, p.flags.unicodeSets); ok {
				return pe, nil
			}
			break
		}
		if c == '=' && !hasName {
			p.pos++
			if !propertyNameKnown(buf.String()) {
				break
			}
			name, hasName = buf.String(), true
			buf.Reset()
			continue
		}
		if c < 0x80 && (isASCIIAlpha(c) || isASCIIDigit(c) || c == '_') {
			p.pos++
			buf.WriteByte(byte(c))
			continue
		}
		break
	}
	return propertyEscape{}, parseError("Invalid property name")
}
