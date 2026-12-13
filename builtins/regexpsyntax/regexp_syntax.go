// Package regexpsyntax implements ECMAScript regular expression pattern syntax validation.
package regexpsyntax

import (
	"math"
	"strings"
	"unicode/utf8"
)

// Mode selects the ECMAScript regular expression syntax mode.
type Mode uint8

const (
	// ModeLegacy is Annex B / non-Unicode mode (neither u nor v flag).
	ModeLegacy Mode = iota
	// ModeUnicode is Unicode mode (u flag).
	ModeUnicode
	// ModeUnicodeSets is Unicode Sets mode (v flag).
	ModeUnicodeSets
)

// Code identifies a regular expression syntax error.
type Code uint8

const (
	// CodeNone means there is no syntax error.
	CodeNone Code = iota
	// CodePatternTooLarge reports a pattern too large to compile.
	CodePatternTooLarge
	// CodeQuantifierOutOfOrder reports a {} quantifier whose numbers are out of
	// order.
	CodeQuantifierOutOfOrder
	// CodeQuantifierWithoutAtom reports a quantifier with nothing before it to
	// repeat.
	CodeQuantifierWithoutAtom
	// CodeQuantifierTooLarge reports a number too large in a {} quantifier.
	CodeQuantifierTooLarge
	// CodeQuantifierIncomplete reports an incomplete {} quantifier in a Unicode
	// pattern.
	CodeQuantifierIncomplete
	// CodeCantQuantifyAtom reports a quantifier that cannot follow what precedes
	// it.
	CodeCantQuantifyAtom
	// CodeMissingParentheses reports a group that is missing its closing
	// parenthesis.
	CodeMissingParentheses
	// CodeBracketUnmatched reports a lone ] or } in a Unicode pattern.
	CodeBracketUnmatched
	// CodeParenthesesUnmatched reports a closing parenthesis with no group to
	// close.
	CodeParenthesesUnmatched
	// CodeParenthesesTypeInvalid reports an unrecognized character after (?.
	CodeParenthesesTypeInvalid
	// CodeInvalidGroupName reports a group name that is not a valid identifier.
	CodeInvalidGroupName
	// CodeDuplicateGroupName reports a group name used by more than one group.
	CodeDuplicateGroupName
	// CodeCharacterClassUnmatched reports a character class missing its closing
	// bracket.
	CodeCharacterClassUnmatched
	// CodeCharacterClassRangeOutOfOrder reports a character class range whose ends
	// are out of order.
	CodeCharacterClassRangeOutOfOrder
	// CodeCharacterClassRangeInvalid reports a character class range with a class
	// as one end, in a Unicode pattern.
	CodeCharacterClassRangeInvalid
	// CodeClassStringDisjunctionUnmatched reports a class string disjunction
	// missing its closing brace.
	CodeClassStringDisjunctionUnmatched
	// CodeEscapeUnterminated reports a backslash at the end of the pattern.
	CodeEscapeUnterminated
	// CodeInvalidUnicodeEscape reports a malformed \u escape.
	CodeInvalidUnicodeEscape
	// CodeInvalidUnicodeCodePointEscape reports a malformed \u{} code point
	// escape.
	CodeInvalidUnicodeCodePointEscape
	// CodeInvalidBackreference reports a numeric backreference to a group that
	// does not exist, in a Unicode pattern.
	CodeInvalidBackreference
	// CodeInvalidNamedBackReference reports a malformed \k<> named backreference.
	CodeInvalidNamedBackReference
	// CodeInvalidIdentityEscape reports a backslash before a character that cannot
	// be escaped in a Unicode pattern.
	CodeInvalidIdentityEscape
	// CodeInvalidOctalEscape reports a backslash and digits that would be an octal escape, in a Unicode pattern.
	CodeInvalidOctalEscape
	// CodeInvalidControlLetterEscape reports a malformed \c escape in a Unicode
	// pattern.
	CodeInvalidControlLetterEscape
	// CodeInvalidUnicodePropertyExpression reports a malformed Unicode property
	// expression.
	CodeInvalidUnicodePropertyExpression
	// CodeInvalidClassSetOperation reports an invalid operation in a class set.
	CodeInvalidClassSetOperation
	// CodeNegatedClassSetMayContainStrings reports a negated class set that may
	// contain strings.
	CodeNegatedClassSetMayContainStrings
	// CodeInvalidClassSetCharacter reports a character that is invalid in a class
	// set.
	CodeInvalidClassSetCharacter
	// CodeInvalidRegularExpressionModifier reports an invalid regular expression
	// modifier.
	CodeInvalidRegularExpressionModifier
	// CodeTooManyCaptures reports a pattern with more captures than are allowed.
	CodeTooManyCaptures
)

var codeMessages = [...]string{
	CodeNone:                             "",
	CodePatternTooLarge:                  "regular expression too large",
	CodeQuantifierOutOfOrder:             "numbers out of order in {} quantifier",
	CodeQuantifierWithoutAtom:            "nothing to repeat",
	CodeQuantifierTooLarge:               "number too large in {} quantifier",
	CodeQuantifierIncomplete:             "incomplete {} quantifier for Unicode pattern",
	CodeCantQuantifyAtom:                 "invalid quantifier",
	CodeMissingParentheses:               "missing )",
	CodeBracketUnmatched:                 "unmatched ] or } bracket for Unicode pattern",
	CodeParenthesesUnmatched:             "unmatched parentheses",
	CodeParenthesesTypeInvalid:           "unrecognized character after (?",
	CodeInvalidGroupName:                 "invalid group specifier name",
	CodeDuplicateGroupName:               "duplicate group specifier name",
	CodeCharacterClassUnmatched:          "missing terminating ] for character class",
	CodeCharacterClassRangeOutOfOrder:    "range out of order in character class",
	CodeCharacterClassRangeInvalid:       "invalid range in character class for Unicode pattern",
	CodeClassStringDisjunctionUnmatched:  "missing terminating } for class string disjunction",
	CodeEscapeUnterminated:               "\\ at end of pattern",
	CodeInvalidUnicodeEscape:             "invalid Unicode \\u escape",
	CodeInvalidUnicodeCodePointEscape:    "invalid Unicode code point \\u{} escape",
	CodeInvalidBackreference:             "invalid backreference for Unicode pattern",
	CodeInvalidNamedBackReference:        "invalid \\k<> named backreference",
	CodeInvalidIdentityEscape:            "invalid escaped character for Unicode pattern",
	CodeInvalidOctalEscape:               "invalid octal escape for Unicode pattern",
	CodeInvalidControlLetterEscape:       "invalid \\c escape for Unicode pattern",
	CodeInvalidUnicodePropertyExpression: "invalid property expression",
	CodeInvalidClassSetOperation:         "invalid operation in class set",
	CodeNegatedClassSetMayContainStrings: "negated class set may contain strings",
	CodeInvalidClassSetCharacter:         "invalid class set character",
	CodeInvalidRegularExpressionModifier: "invalid regular expression modifier",
	CodeTooManyCaptures:                  "too many captures",
}

// Message returns the syntax error description without any leading prefix.
func (c Code) Message() string {
	if int(c) < len(codeMessages) {
		return codeMessages[c]
	}
	return ""
}

// Unicode provides Unicode property and identifier queries to the pattern validator.
type Unicode interface {
	// Property reports whether \p{expression} is valid in mode, and whether it may match strings.
	Property(expression string, mode Mode) (mayMatchStrings bool, ok bool)
	// Identifier reports whether ch may start (start=true) or continue a group name beyond ASCII.
	Identifier(ch uint32, start bool) bool
}

const (
	maxPatternLen = 1024 * 1024
	maxCaptures   = (1 << 16) / 2
	noChar        = math.MaxUint32
)

// Check validates a UTF-16 regular expression pattern in mode, returning the first
// syntax error Code encountered, or CodeNone if the pattern is syntactically valid.
func Check(pattern []uint16, mode Mode, unicode Unicode) Code {
	// Reject oversized patterns immediately before parsing.
	if len(pattern) > maxPatternLen {
		return CodePatternTooLarge
	}
	p := regexpParser{
		data:                pattern,
		mode:                mode,
		unicode:             unicode,
		backReferenceLimit:  math.MaxUint32,
		namedForwardAllowed: true,
		names:               newGroupNames(),
		forwardNames:        make(map[string]struct{}),
		properties:          make(map[string]propResult),
	}
	p.tokens()
	if p.err == CodeNone {
		p.illegalReferences()
	}
	return p.err
}

type propResult struct {
	strings bool
	ok      bool
}

type rxToken uint8

const (
	tokNotAtom rxToken = iota
	tokAtom
	tokLookbehind
	tokSetDisjunction
	tokSetDisjunctionStrings
)

type escapeMode uint8

const (
	escNormal escapeMode = iota
	escClass
	escClassSet
	escStringDisjunction
)

type parenKind uint8

const (
	parenSubpattern parenKind = iota
	parenAssertion
	parenLookbehind
)

type itemKind uint8

const (
	itemOther itemKind = iota
	itemChar
	itemClass
)

type rxItem struct {
	kind    itemKind
	ch      uint32
	strings bool
}

// groupNames tracks named capturing groups across alternatives using union-find
// so duplicate names are rejected within the same alternative while allowed across |.
type groupNames struct {
	all     map[string]int
	joined  []int
	current []bool
	open    []openAlt
}

type openAlt struct {
	at      int
	earlier []int
}

func newGroupNames() groupNames {
	return groupNames{
		all:     make(map[string]int),
		joined:  []int{0},
		current: []bool{true},
		open:    []openAlt{{at: 0}},
	}
}

func (g *groupNames) newSet() int {
	id := len(g.joined)
	g.joined = append(g.joined, id)
	g.current = append(g.current, true)
	return id
}

func (g *groupNames) whole(set int) int {
	for g.joined[set] != set {
		g.joined[set] = g.joined[g.joined[set]]
		set = g.joined[set]
	}
	return set
}

func (g *groupNames) nextAlternative() {
	// Close the current alternative set and start a sibling alternative.
	next := g.newSet()
	if len(g.open) == 0 {
		return
	}
	top := &g.open[len(g.open)-1]
	done := top.at
	top.at = next
	top.earlier = append(top.earlier, done)
	g.current[g.whole(done)] = false
}

func (g *groupNames) push() {
	at := g.newSet()
	g.open = append(g.open, openAlt{at: at})
}

func (g *groupNames) pop() {
	// Merge all alternatives of the closing group into the enclosing alternative.
	if len(g.open) < 2 {
		return
	}
	top := g.open[len(g.open)-1]
	g.open = g.open[:len(g.open)-1]
	sets := append(top.earlier, top.at)
	outer := g.whole(g.open[len(g.open)-1].at)
	for _, s := range sets {
		g.joined[g.whole(s)] = outer
	}
}

func (g *groupNames) add(name string) bool {
	// Reject if the name's last use is still active in the current alternative.
	if last, ok := g.all[name]; ok {
		if g.current[g.whole(last)] {
			return false
		}
	}
	at := 0
	if len(g.open) > 0 {
		at = g.open[len(g.open)-1].at
	}
	g.all[name] = at
	return true
}

type regexpParser struct {
	data                []uint16
	i                   int
	mode                Mode
	unicode             Unicode
	err                 Code
	backReferenceLimit  uint32
	subpatterns         uint32
	maxBackReference    uint32
	captures            uint32
	namedForwardAllowed bool
	kIdentitySeen       bool
	parens              []parenKind
	names               groupNames
	forwardNames        map[string]struct{}
	properties          map[string]propResult
}

func (p *regexpParser) set(c Code)        { p.err = c }
func (p *regexpParser) failed() bool      { return p.err != CodeNone }
func (p *regexpParser) unicodeMode() bool { return p.mode != ModeLegacy }
func (p *regexpParser) atEnd() bool       { return p.i >= len(p.data) }

func (p *regexpParser) peek() uint32 {
	if p.i >= len(p.data) {
		return 0
	}
	return uint32(p.data[p.i])
}

func (p *regexpParser) peekIsDigit() bool {
	return !p.atEnd() && p.peek() >= '0' && p.peek() <= '9'
}

func (p *regexpParser) consume() uint32 {
	c := p.peek()
	p.i++
	return c
}

func (p *regexpParser) tryConsume(c byte) bool {
	if !p.atEnd() && p.peek() == uint32(c) {
		p.i++
		return true
	}
	return false
}

func (p *regexpParser) consumeNumber() uint64 {
	// Parse an unsigned decimal integer, saturating to MaxUint64 on overflow.
	var n uint64
	overflow := false
	for p.peekIsDigit() {
		d := uint64(p.consume() - '0')
		if n > (math.MaxUint64-d)/10 {
			overflow = true
		} else {
			n = n*10 + d
		}
	}
	if overflow {
		return math.MaxUint64
	}
	return n
}

func hexVal(c uint32) (uint32, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	default:
		return 0, false
	}
}

func (p *regexpParser) tryConsumeHex(count int) uint32 {
	// Attempt to consume exactly count hex digits, restoring cursor on failure.
	start := p.i
	var n uint32
	for range count {
		if p.atEnd() {
			p.i = start
			return noChar
		}
		d, ok := hexVal(p.peek())
		if !ok {
			p.i = start
			return noChar
		}
		p.i++
		n = (n << 4) | d
	}
	return n
}

func (p *regexpParser) consumePossiblePair(groupName bool) uint32 {
	// Combine UTF-16 surrogate pairs in Unicode mode or group names.
	ch := p.consume()
	if ch >= 0xD800 && ch < 0xDC00 && (p.unicodeMode() || groupName) && !p.atEnd() {
		low := p.peek()
		if low >= 0xDC00 && low < 0xE000 {
			p.i++
			return 0x10000 + ((ch - 0xD800) << 10) + (low - 0xDC00)
		}
	}
	return ch
}

func (p *regexpParser) identityEscapeError(ch uint32, mode escapeMode) bool {
	// Enforce Unicode identity escape character sets.
	if !p.unicodeMode() {
		return false
	}
	allowed := "^$\\.*+?()[]{}|/"
	if mode == escClassSet || mode == escStringDisjunction {
		allowed = "^$\\.*+?()[]{}|/&-!#%,:;<=>@\x60~"
	}
	if ch == 0 || (ch < 128 && strings.IndexByte(allowed, byte(ch)) < 0) {
		p.set(CodeInvalidIdentityEscape)
		return true
	}
	return false
}

func (p *regexpParser) tokens() {
	// Parse top-level and grouped pattern tokens sequentially.
	last := tokNotAtom
	for !p.atEnd() {
		switch p.peek() {
		case '|':
			p.consume()
			last = tokNotAtom
			p.names.nextAlternative()
		case '(':
			p.parenthesesBegin()
			last = tokNotAtom
		case ')':
			last = p.parenthesesEnd()
		case '^', '$':
			p.consume()
			last = tokNotAtom
		case '.':
			p.consume()
			last = tokAtom
		case '[':
			if p.mode == ModeUnicodeSets {
				p.classSet()
			} else {
				p.characterClass()
			}
			last = tokAtom
		case ']', '}':
			if p.unicodeMode() {
				p.set(CodeBracketUnmatched)
			} else {
				p.consume()
				last = tokAtom
			}
		case '\\':
			last, _ = p.escape(escNormal)
		case '*', '+', '?':
			p.consume()
			p.quantifier(last)
			last = tokNotAtom
		case '{':
			last = p.braceQuantifier(last)
		default:
			p.consumePossiblePair(false)
			last = tokAtom
		}
		if p.failed() {
			return
		}
	}
	if len(p.parens) > 0 {
		p.set(CodeMissingParentheses)
	}
}

func (p *regexpParser) braceQuantifier(last rxToken) rxToken {
	// Parse {n}, {n,}, or {n,m} quantifiers; backtrack in legacy mode if incomplete.
	start := p.i
	p.consume()
	done := false
	if p.peekIsDigit() {
		minVal := p.consumeNumber()
		maxVal := minVal
		if p.tryConsume(',') {
			if p.peekIsDigit() {
				maxVal = p.consumeNumber()
			} else {
				maxVal = math.MaxUint64
			}
		}
		if p.tryConsume('}') {
			if minVal == math.MaxUint64 {
				p.set(CodeQuantifierTooLarge)
			} else if minVal <= maxVal {
				p.quantifier(last)
			} else {
				p.set(CodeQuantifierOutOfOrder)
			}
			last = tokNotAtom
			done = true
		}
	}
	if !done {
		if p.unicodeMode() {
			p.set(CodeQuantifierIncomplete)
		} else {
			p.i = start
			p.consumePossiblePair(false)
			last = tokAtom
		}
	}
	return last
}

func (p *regexpParser) quantifier(last rxToken) {
	switch last {
	case tokAtom:
		p.tryConsume('?')
	case tokLookbehind:
		p.set(CodeCantQuantifyAtom)
	default:
		p.set(CodeQuantifierWithoutAtom)
	}
}

func (p *regexpParser) countCaptures() {
	p.captures++
	if p.captures > maxCaptures {
		p.set(CodeTooManyCaptures)
	}
}

func (p *regexpParser) parenthesesBegin() {
	// Parse capturing, non-capturing, lookahead, lookbehind, named, or modifier groups.
	p.consume()
	kind := parenSubpattern
	nonCapturing := false
	if p.tryConsume('?') {
		if p.atEnd() {
			p.set(CodeParenthesesTypeInvalid)
			return
		}
		switch p.peek() {
		case ':':
			p.consume()
			nonCapturing = true
		case '=', '!':
			p.consume()
			kind = parenAssertion
		case '<':
			p.consume()
			name, ok := p.groupName()
			if !p.failed() {
				if ok {
					if p.kIdentitySeen {
						p.set(CodeInvalidNamedBackReference)
					} else if p.names.add(name) {
						p.countCaptures()
					} else {
						p.set(CodeDuplicateGroupName)
					}
				} else if p.tryConsume('=') || p.tryConsume('!') {
					kind = parenLookbehind
				} else {
					p.set(CodeInvalidGroupName)
				}
			}
		case 'i', 'm', 's', '-':
			nonCapturing = true
			p.modifiers()
		default:
			p.set(CodeParenthesesTypeInvalid)
		}
	} else {
		p.countCaptures()
	}
	if kind == parenSubpattern && !nonCapturing {
		p.subpatterns++
	}
	p.parens = append(p.parens, kind)
	p.names.push()
}

func (p *regexpParser) modifiers() {
	// Validate (?ims-ims: modifier group flags.
	var setBits, unsetBits uint8
	negated := false
	for !p.atEnd() {
		c := p.consume()
		if c == ':' {
			break
		}
		var bit uint8
		switch c {
		case 'i':
			bit = 1
		case 'm':
			bit = 2
		case 's':
			bit = 4
		case '-':
			if negated {
				p.set(CodeInvalidRegularExpressionModifier)
			}
			negated = true
			continue
		default:
			p.set(CodeParenthesesTypeInvalid)
			continue
		}
		side := &setBits
		if negated {
			side = &unsetBits
		}
		if *side&bit != 0 {
			p.err = CodeInvalidRegularExpressionModifier
		}
		*side |= bit
	}
	if p.failed() {
		return
	}
	if (setBits&unsetBits) != 0 || (setBits == 0 && unsetBits == 0) {
		p.set(CodeInvalidRegularExpressionModifier)
	}
}

func (p *regexpParser) parenthesesEnd() rxToken {
	// Pop matching paren and classify whether the closed group is quantifiable.
	p.consume()
	if len(p.parens) == 0 {
		p.set(CodeParenthesesUnmatched)
		return tokNotAtom
	}
	kind := p.parens[len(p.parens)-1]
	p.parens = p.parens[:len(p.parens)-1]
	p.names.pop()
	switch kind {
	case parenLookbehind:
		return tokLookbehind
	case parenSubpattern:
		return tokAtom
	case parenAssertion:
		if p.mode == ModeLegacy {
			return tokAtom
		}
		return tokNotAtom
	default:
		return tokNotAtom
	}
}

func (p *regexpParser) illegalReferences() {
	// Validate numeric and named backreferences after full pass, reparsing in legacy mode if needed.
	reparse := false
	if p.maxBackReference > p.subpatterns {
		if p.unicodeMode() {
			p.set(CodeInvalidBackreference)
			return
		}
		p.backReferenceLimit = p.subpatterns
		reparse = true
	}
	if p.kIdentitySeen && len(p.names.all) > 0 {
		p.set(CodeInvalidNamedBackReference)
		return
	}
	illegalForward := false
	if len(p.forwardNames) > 0 {
		if len(p.names.all) == 0 {
			illegalForward = true
		} else {
			for n := range p.forwardNames {
				if _, ok := p.names.all[n]; !ok {
					illegalForward = true
					break
				}
			}
		}
	}
	if illegalForward {
		if p.unicodeMode() || len(p.names.all) > 0 {
			p.set(CodeInvalidNamedBackReference)
			return
		}
		p.namedForwardAllowed = false
		reparse = true
	}
	if reparse {
		p.i = 0
		p.subpatterns = 0
		p.maxBackReference = 0
		p.kIdentitySeen = false
		p.parens = p.parens[:0]
		p.names = newGroupNames()
		clear(p.forwardNames)
		p.tokens()
	}
}

func (p *regexpParser) escape(mode escapeMode) (rxToken, rxItem) {
	// Parse escape sequences in normal, character class, class set, or string disjunction contexts.
	p.consume()
	if p.atEnd() {
		p.set(CodeEscapeUnterminated)
		return tokNotAtom, rxItem{kind: itemOther}
	}
	c := p.peek()
	chItem := func(ch uint32) (rxToken, rxItem) {
		return tokAtom, rxItem{kind: itemChar, ch: ch}
	}

	// Handle the escape by its first character: boundary escapes, class escapes,
	// numbers as backreferences or octal, and control and Unicode escapes.
	switch c {
	case 'b':
		p.consume()
		if mode == escNormal {
			return tokNotAtom, rxItem{kind: itemOther}
		}
		return chItem(8)
	case 'B':
		p.consume()
		if mode == escNormal {
			return tokNotAtom, rxItem{kind: itemOther}
		}
		p.identityEscapeError(c, mode)
		return chItem(c)
	case 'd', 's', 'w', 'D', 'S', 'W':
		p.consume()
		if mode == escStringDisjunction {
			return chItem(c)
		}
		return tokAtom, rxItem{kind: itemClass}
	case '0':
		p.consume()
		if !p.peekIsDigit() {
			return chItem(0)
		}
		if p.unicodeMode() {
			p.set(CodeInvalidOctalEscape)
			return chItem(0)
		}
		return chItem(p.consumeOctal(2))
	case '1', '2', '3', '4', '5', '6', '7', '8', '9':
		if mode == escNormal {
			start := p.i
			n64 := p.consumeNumber()
			n := uint32(math.MaxUint32)
			if n64 <= math.MaxUint32 {
				n = uint32(n64)
			}
			if n <= p.backReferenceLimit {
				if n > p.maxBackReference {
					p.maxBackReference = n
				}
				return tokAtom, rxItem{kind: itemOther}
			}
			p.i = start
			if p.unicodeMode() {
				p.set(CodeInvalidBackreference)
				return tokAtom, rxItem{kind: itemOther}
			}
		}
		if p.unicodeMode() {
			p.set(CodeInvalidOctalEscape)
			return tokAtom, rxItem{kind: itemOther}
		}
		if p.peek() < '8' {
			return chItem(p.consumeOctal(3))
		}
		return chItem(p.consume())
	case 'f':
		p.consume()
		return chItem(0x0C)
	case 'n':
		p.consume()
		return chItem(0x0A)
	case 'r':
		p.consume()
		return chItem(0x0D)
	case 't':
		p.consume()
		return chItem(0x09)
	case 'v':
		p.consume()
		return chItem(0x0B)
	case 'c':
		start := p.i
		p.consume()
		if !p.atEnd() {
			ctrl := p.consume()
			if (ctrl >= 'a' && ctrl <= 'z') || (ctrl >= 'A' && ctrl <= 'Z') {
				return chItem(ctrl & 0x1F)
			}
			if p.unicodeMode() {
				p.set(CodeInvalidControlLetterEscape)
				return chItem(0)
			}
			if mode != escNormal && ((ctrl >= '0' && ctrl <= '9') || ctrl == '_') {
				return chItem(ctrl & 0x1F)
			}
		}
		if p.unicodeMode() {
			p.set(CodeInvalidIdentityEscape)
			return chItem(0)
		}
		p.i = start
		return chItem('\\')
	case 'x':
		p.consume()
		x := p.tryConsumeHex(2)
		if x == noChar {
			p.identityEscapeError('x', mode)
			return chItem('x')
		}
		return chItem(x)
	case 'k':
		p.consume()
		start := p.i
		if mode == escNormal && p.tryConsume('<') {
			name, ok := p.groupName()
			if p.failed() {
				return tokAtom, rxItem{kind: itemOther}
			}
			if ok {
				if _, exists := p.names.all[name]; exists {
					return tokAtom, rxItem{kind: itemOther}
				}
				if p.namedForwardAllowed {
					p.forwardNames[name] = struct{}{}
					return tokAtom, rxItem{kind: itemOther}
				}
			}
		}
		p.i = start
		if !p.identityEscapeError('k', mode) {
			p.kIdentitySeen = true
		}
		return chItem('k')
	case 'p', 'P':
		e := p.consume()
		if p.mode == ModeLegacy || mode == escStringDisjunction {
			p.identityEscapeError(e, mode)
			return chItem(e)
		}
		if !p.atEnd() && p.peek() == '{' {
			p.consume()
			hasStrings, ok := p.propertyExpression()
			if !ok {
				return tokAtom, rxItem{kind: itemOther}
			}
			if e == 'P' && hasStrings {
				p.set(CodeNegatedClassSetMayContainStrings)
				return tokAtom, rxItem{kind: itemOther}
			}
			return tokAtom, rxItem{kind: itemClass, strings: hasStrings}
		}
		p.set(CodeInvalidUnicodePropertyExpression)
		return tokAtom, rxItem{kind: itemOther}
	case 'q':
		e := p.consume()
		if mode == escClassSet {
			if !p.atEnd() && p.peek() == '{' {
				hasStrings := p.stringDisjunction()
				if hasStrings {
					return tokSetDisjunctionStrings, rxItem{kind: itemOther}
				}
				return tokSetDisjunction, rxItem{kind: itemOther}
			}
			p.set(CodeInvalidUnicodePropertyExpression)
		}
		p.identityEscapeError(e, mode)
		return chItem(e)
	case 'u':
		cp := p.unicodeEscape(false)
		if p.failed() {
			return tokAtom, rxItem{kind: itemOther}
		}
		if cp == noChar {
			return chItem('u')
		}
		return chItem(cp)
	default:
		if c == '-' && p.unicodeMode() && mode != escNormal {
			return chItem(p.consume())
		}
		if p.identityEscapeError(c, mode) {
			return tokAtom, rxItem{kind: itemOther}
		}
		return chItem(p.consume())
	}
}

func (p *regexpParser) consumeOctal(count int) uint32 {
	// Consume up to count octal digits, stopping before the value would exceed \377.
	var v uint32
	for range count {
		if v >= 32 || p.atEnd() || p.peek() < '0' || p.peek() > '7' {
			break
		}
		v = v*8 + (p.consume() - '0')
	}
	return v
}

func (p *regexpParser) unicodeEscape(groupName bool) uint32 {
	// Parse \uXXXX, \u{X...} and surrogate-pair escapes after the backslash.
	unicode := p.unicodeMode() || groupName
	if !p.tryConsume('u') || p.atEnd() {
		if unicode {
			p.set(CodeInvalidUnicodeEscape)
		}
		return noChar
	}
	if unicode && p.tryConsume('{') {
		var cp uint32
		for {
			if p.atEnd() {
				p.set(CodeInvalidUnicodeCodePointEscape)
				return noChar
			}
			d, ok := hexVal(p.peek())
			if !ok {
				p.set(CodeInvalidUnicodeCodePointEscape)
				return noChar
			}
			p.consume()
			cp = (cp << 4) | d
			if cp > 0x10FFFF {
				p.set(CodeInvalidUnicodeCodePointEscape)
				return noChar
			}
			if p.atEnd() || p.peek() == '}' {
				break
			}
		}
		if !p.tryConsume('}') {
			p.set(CodeInvalidUnicodeCodePointEscape)
			return noChar
		}
		return cp
	}
	unit := p.tryConsumeHex(4)
	if unit == noChar {
		if unicode {
			p.set(CodeInvalidUnicodeEscape)
		}
		return noChar
	}
	if unit >= 0xD800 && unit < 0xDC00 && unicode && len(p.data)-p.i >= 6 && p.peek() == '\\' {
		start := p.i
		p.consume()
		if p.tryConsume('u') {
			low := p.tryConsumeHex(4)
			if low >= 0xDC00 && low < 0xE000 {
				return 0x10000 + ((unit - 0xD800) << 10) + (low - 0xDC00)
			}
		}
		p.i = start
	}
	return unit
}

func (p *regexpParser) identifierChar() uint32 {
	if p.tryConsume('\\') {
		return p.unicodeEscape(true)
	}
	return p.consumePossiblePair(true)
}

func (p *regexpParser) isIdentifier(ch uint32, start bool) bool {
	// ASCII letters, _ and $ (plus digits when continuing); ZWNJ/ZWJ may continue a name.
	if ch < 128 {
		return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') ||
			ch == '_' || ch == '$' || (!start && ch >= '0' && ch <= '9')
	}
	if ch == noChar {
		return false
	}
	if !start && (ch == 0x200C || ch == 0x200D) {
		return true
	}
	if p.unicode == nil {
		return false
	}
	return p.unicode.Identifier(ch, start)
}

// appendCodePoint encodes ch as UTF-8, or as generalized (WTF-8) UTF-8 for lone
// surrogates, so distinct code point sequences always yield distinct strings.
func appendCodePoint(b []byte, ch uint32) []byte {
	if ch >= 0xD800 && ch < 0xE000 {
		return append(b, byte(0xE0|ch>>12), byte(0x80|(ch>>6)&0x3F), byte(0x80|ch&0x3F))
	}
	return utf8.AppendRune(b, rune(ch))
}

// groupName parses a group name up to '>', reporting false (with the position
// restored) when there is none.
func (p *regexpParser) groupName() (string, bool) {
	// Parse identifier-start followed by identifier-part code points until '>'.
	if p.atEnd() {
		return "", false
	}
	start := p.i
	ch := p.identifierChar()
	if p.isIdentifier(ch, true) {
		name := appendCodePoint(nil, ch)
		for !p.atEnd() {
			ch := p.identifierChar()
			if ch == '>' {
				return string(name), true
			}
			if !p.isIdentifier(ch, false) {
				break
			}
			name = appendCodePoint(name, ch)
		}
	}
	p.i = start
	return "", false
}

func propertyChar(c uint32) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '='
}

// propertyExpression parses \p{...} after the brace, returning whether the property
// may match strings, and false for ok after setting an error.
func (p *regexpParser) propertyExpression() (hasStrings bool, ok bool) {
	// Scan property name characters up to '}' and cache the Unicode lookup.
	if p.atEnd() || !propertyChar(p.peek()) {
		p.set(CodeInvalidUnicodePropertyExpression)
		return false, false
	}
	var text strings.Builder
	equals := false
	errors := false
	text.WriteByte(byte(p.consume()))
	for !p.atEnd() {
		c := p.consume()
		if c == '}' {
			if errors {
				break
			}
			key := text.String()
			found, cached := p.properties[key]
			if !cached {
				if p.unicode != nil {
					found.strings, found.ok = p.unicode.Property(key, p.mode)
				}
				p.properties[key] = found
			}
			if !found.ok {
				p.set(CodeInvalidUnicodePropertyExpression)
			}
			return found.strings, found.ok
		}
		switch {
		case c == '=':
			if equals {
				errors = true
			}
			equals = true
			text.WriteByte('=')
		case !propertyChar(c):
			errors = true
		default:
			text.WriteByte(byte(c))
		}
	}
	p.set(CodeInvalidUnicodePropertyExpression)
	return false, false
}

// ---------- classes ----------

type classState uint8

const (
	classEmpty classState = iota
	classCached
	classCachedHyphen
	classAfterClass
	classAfterClassHyphen
)

func (p *regexpParser) characterClass() {
	// Validate a legacy or u-mode [...] class, checking range order and class ranges.
	p.consume()
	p.tryConsume('^')
	unicode := p.mode == ModeUnicode
	state := classEmpty
	var cached uint32
	for !p.atEnd() {
		var item rxItem
		switch p.peek() {
		case ']':
			p.consume()
			return
		case '\\':
			_, item = p.escape(escClass)
		default:
			c := p.consumePossiblePair(false)
			if c == '-' && state == classAfterClass {
				state = classAfterClassHyphen
				continue
			}
			if c == '-' && state == classCached {
				state = classCachedHyphen
				continue
			}
			item = rxItem{kind: itemChar, ch: c}
		}
		if p.failed() {
			return
		}
		switch item.kind {
		case itemChar:
			switch state {
			case classEmpty, classAfterClass, classCached:
				cached = item.ch
				state = classCached
			case classCachedHyphen:
				if item.ch < cached {
					p.set(CodeCharacterClassRangeOutOfOrder)
					return
				}
				state = classEmpty
			case classAfterClassHyphen:
				if unicode {
					p.set(CodeCharacterClassRangeInvalid)
					return
				}
				state = classEmpty
			}
		case itemClass:
			switch state {
			case classEmpty, classAfterClass, classCached:
				state = classAfterClass
			case classCachedHyphen, classAfterClassHyphen:
				if unicode {
					p.set(CodeCharacterClassRangeInvalid)
					return
				}
				state = classEmpty
			}
		}
	}
	p.set(CodeCharacterClassUnmatched)
}

func (p *regexpParser) classSet() {
	// Validate a v-mode [...] class set with nesting, operators and string disjunctions.
	p.consume()
	inverted := p.tryConsume('^')
	set := newClassSet(inverted)
	for !p.atEnd() {
		switch c := p.peek(); c {
		case ']':
			p.consume()
			if set.nestedEnd(&p.err) {
				return
			}
		case '[':
			p.consume()
			invert := p.tryConsume('^')
			set.nestedBegin(invert, &p.err)
		case '\\':
			if !set.canTakeOperand(&p.err) {
				p.set(CodeInvalidClassSetOperation)
				return
			}
			token, item := p.escape(escClassSet)
			if p.failed() {
				return
			}
			switch item.kind {
			case itemChar:
				set.character(item.ch, false, &p.err)
			case itemClass:
				set.builtin(item.strings, &p.err)
			}
			set.computeStrings(token == tokSetDisjunctionStrings)
			if token == tokSetDisjunction || token == tokSetDisjunctionStrings {
				set.afterOperand(&p.err)
			}
		case '-', '&':
			start := p.i
			p.consume()
			if p.atEnd() {
				p.set(CodeCharacterClassUnmatched)
				return
			}
			if p.peek() == c {
				p.consume()
				if p.atEnd() || p.peek() == c {
					p.set(CodeInvalidClassSetCharacter)
					return
				}
				op := setOpIntersection
				if c == '-' {
					op = setOpSubtraction
				}
				set.operator(op, &p.err)
			} else {
				p.i = start
				p.classSetChar(set)
			}
		default:
			p.classSetChar(set)
		}
		if p.failed() {
			return
		}
	}
	p.set(CodeCharacterClassUnmatched)
}

func (p *regexpParser) classSetChar(set *classSet) {
	c := p.classSetCharacter()
	if c == noChar {
		return
	}
	set.character(c, true, &p.err)
}

func (p *regexpParser) classSetCharacter() uint32 {
	// Reject syntax characters and doubled reserved punctuators in class sets.
	c := p.consumePossiblePair(false)
	if c == 0 {
		p.set(CodeInvalidClassSetCharacter)
		return noChar
	}
	if c < 128 {
		if strings.IndexByte("()[]{}/|", byte(c)) >= 0 {
			p.set(CodeInvalidClassSetCharacter)
			return noChar
		}
		if !p.atEnd() && p.peek() == c && strings.IndexByte("&!#$%*+,.:;<=>?@^\x60~", byte(c)) >= 0 {
			p.set(CodeInvalidClassSetOperation)
			return noChar
		}
	}
	return c
}

// stringDisjunction parses \q{...} at the brace, reporting whether it holds a
// string longer than one character.
func (p *regexpParser) stringDisjunction() bool {
	// Consume alternatives separated by '|' and track whether any exceeds one char.
	p.consume()
	hasStrings := false
	length := 0
	for !p.atEnd() {
		switch p.peek() {
		case '}':
			p.consume()
			return hasStrings
		case '\\':
			if _, item := p.escape(escStringDisjunction); item.kind == itemChar {
				length++
			}
		case '|':
			p.consume()
			length = 0
		case '-':
			p.consume()
			p.set(CodeInvalidClassSetCharacter)
			return hasStrings
		default:
			if p.classSetCharacter() == noChar {
				return hasStrings
			}
			length++
		}
		if length > 1 {
			hasStrings = true
		}
		if p.failed() {
			return hasStrings
		}
	}
	p.set(CodeClassStringDisjunctionUnmatched)
	return hasStrings
}

type setOp uint8

const (
	setOpDefault setOp = iota
	setOpUnion
	setOpSubtraction
	setOpIntersection
)

type setState uint8

const (
	setEmpty setState = iota
	setCached
	setCachedHyphen
	setAfterClass
	setAfterClassHyphen
	setAfterRange
	setAfterOperand
	setAfterOperator
)

type setFrame struct {
	op       setOp
	strings  bool
	inverted bool
}

// classSet is the state kept while validating a v-mode class.
type classSet struct {
	state    setState
	op       setOp
	strings  bool
	inverted bool
	cached   uint32
	nesting  []setFrame
}

func newClassSet(inverted bool) *classSet {
	return &classSet{state: setEmpty, op: setOpDefault, inverted: inverted}
}

func (s *classSet) unionActive() bool {
	return s.op == setOpDefault || s.op == setOpUnion
}

func (s *classSet) flush(err *Code) {
	switch s.state {
	case setCached:
		s.state = setEmpty
	case setCachedHyphen, setAfterClassHyphen:
		*err = CodeInvalidClassSetCharacter
	}
}

func (s *classSet) unionIfDefault() {
	if s.op == setOpDefault {
		s.op = setOpUnion
	}
}

func (s *classSet) nestedBegin(invert bool, err *Code) {
	// Flush the pending element, save the enclosing class's state, and start the
	// nested class empty with the given inversion.
	s.flush(err)
	s.nesting = append(s.nesting, setFrame{op: s.op, strings: s.strings, inverted: s.inverted})
	s.op = setOpDefault
	s.strings = false
	s.inverted = invert
}

// nestedEnd ends a class, reporting true when it was the outermost.
func (s *classSet) nestedEnd(err *Code) bool {
	// Flush the pending element, then reject a negated class that may contain
	// strings, and reject a dangling operator or hyphen at the end of the
	// outermost class.
	s.flush(err)
	if s.inverted && s.strings {
		*err = CodeNegatedClassSetMayContainStrings
	}
	if len(s.nesting) == 0 {
		switch s.state {
		case setCachedHyphen, setAfterClassHyphen, setAfterOperator:
			*err = CodeInvalidClassSetCharacter
		}
		if s.inverted && s.strings {
			*err = CodeNegatedClassSetMayContainStrings
		}
		return true
	}

	// Pop the enclosing class and restore its state.
	outer := s.nesting[len(s.nesting)-1]
	s.nesting = s.nesting[:len(s.nesting)-1]
	inner := s.strings
	s.op = outer.op
	s.inverted = outer.inverted
	s.strings = outer.strings
	s.state = setAfterOperand

	// Work out whether the class may contain strings, given what the inner class
	// contained.
	s.computeStrings(inner)
	return false
}

func (s *classSet) operator(op setOp, err *Code) {
	if s.state == setEmpty || (s.op != setOpDefault && s.op != op) {
		*err = CodeInvalidClassSetOperation
		return
	}
	s.flush(err)
	s.op = op
	s.state = setAfterOperator
}

func (s *classSet) computeStrings(rhs bool) {
	switch s.op {
	case setOpDefault, setOpUnion:
		s.strings = s.strings || rhs
	case setOpIntersection:
		s.strings = s.strings && rhs
	}
}

func (s *classSet) afterOperand(err *Code) {
	s.flush(err)
	s.state = setAfterOperand
}

func (s *classSet) canTakeOperand(err *Code) bool {
	union := s.unionActive()
	switch s.state {
	case setEmpty, setAfterOperator:
		return true
	case setCached:
		if !union {
			return false
		}
		s.flush(err)
		return true
	default:
		return union
	}
}

func (s *classSet) character(ch uint32, hyphenIsRange bool, err *Code) {
	union := s.unionActive()
	hyphen := ch == '-'
	switch s.state {
	case setAfterClass, setAfterRange, setEmpty, setAfterOperator:
		if s.state == setAfterClass && hyphenIsRange && union && hyphen {
			s.state = setAfterClassHyphen
			return
		}
		if s.state == setAfterClass || s.state == setAfterRange {
			s.unionIfDefault()
		}
		if hyphenIsRange && hyphen {
			*err = CodeInvalidClassSetCharacter
			return
		}
		s.cached = ch
		s.state = setCached
	case setCached:
		if !union {
			*err = CodeInvalidClassSetOperation
			return
		}
		if hyphen {
			s.state = setCachedHyphen
		} else {
			s.unionIfDefault()
			s.cached = ch
		}
	case setCachedHyphen:
		if ch < s.cached {
			*err = CodeCharacterClassRangeOutOfOrder
			return
		}
		s.unionIfDefault()
		s.state = setAfterRange
	case setAfterClassHyphen:
		*err = CodeCharacterClassRangeInvalid
	case setAfterOperand:
		if !union || (hyphenIsRange && hyphen) {
			*err = CodeInvalidClassSetOperation
			return
		}
		s.unionIfDefault()
		s.cached = ch
		s.state = setCached
	}
}

func (s *classSet) builtin(hasStrings bool, err *Code) {
	union := s.unionActive()
	switch s.state {
	case setCached, setAfterRange:
		if s.state == setCached && !union {
			*err = CodeInvalidClassSetOperation
			return
		}
		s.unionIfDefault()
	case setEmpty, setAfterClass, setAfterOperator:
	case setCachedHyphen, setAfterClassHyphen:
		*err = CodeCharacterClassRangeInvalid
		return
	case setAfterOperand:
		if !union {
			*err = CodeInvalidClassSetOperation
		}
	}
	s.computeStrings(hasStrings)
	s.state = setAfterClass
}
