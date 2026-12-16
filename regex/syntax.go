package regex

import (
	"sync"
	"unicode"
)

// syntax.go ports psychoscript's regexp_syntax.rs: the early error check
// that runs on every pattern before regress compiles it, and alone on a
// regular expression literal. It scans UTF-16 code units and reports the
// first error as a V8-style message.

// syntaxMode is the pattern grammar a check uses.
type syntaxMode uint8

const (
	modeLegacy syntaxMode = iota
	modeUnicode
	modeUnicodeSets
)

// Syntax error messages, as psychoscript's Code::message spells them.
const (
	synPatternTooLarge          = "regular expression too large"
	synQuantifierOutOfOrder     = "numbers out of order in {} quantifier"
	synQuantifierWithoutAtom    = "nothing to repeat"
	synQuantifierTooLarge       = "number too large in {} quantifier"
	synQuantifierIncomplete     = "incomplete {} quantifier for Unicode pattern"
	synCantQuantifyAtom         = "invalid quantifier"
	synMissingParentheses       = "missing )"
	synBracketUnmatched         = "unmatched ] or } bracket for Unicode pattern"
	synParenthesesUnmatched     = "unmatched parentheses"
	synParenthesesTypeInvalid   = "unrecognized character after (?"
	synInvalidGroupName         = "invalid group specifier name"
	synDuplicateGroupName       = "duplicate group specifier name"
	synClassUnmatched           = "missing terminating ] for character class"
	synClassRangeOutOfOrder     = "range out of order in character class"
	synClassRangeInvalid        = "invalid range in character class for Unicode pattern"
	synStringDisjunctionOpen    = "missing terminating } for class string disjunction"
	synEscapeUnterminated       = "\\ at end of pattern"
	synInvalidUnicodeEscape     = "invalid Unicode \\u escape"
	synInvalidCodePointEscape   = "invalid Unicode code point \\u{} escape"
	synInvalidBackreference     = "invalid backreference for Unicode pattern"
	synInvalidNamedBackref      = "invalid \\k<> named backreference"
	synInvalidIdentityEscape    = "invalid escaped character for Unicode pattern"
	synInvalidOctalEscape       = "invalid octal escape for Unicode pattern"
	synInvalidControlEscape     = "invalid \\c escape for Unicode pattern"
	synInvalidProperty          = "invalid property expression"
	synInvalidClassSetOperation = "invalid operation in class set"
	synNegatedClassHasStrings   = "negated class set may contain strings"
	synInvalidClassSetCharacter = "invalid class set character"
	synInvalidModifier          = "invalid regular expression modifier"
	synTooManyCaptures          = "too many captures"
)

// Limits of the check.
const (
	maxPattern     = 1024 * 1024
	maxSynCaptures = (1 << 16) / 2
	noChar         = ^uint32(0)
	noLimit        = ^uint32(0)
)

// synToken is what the last term was, for quantifier placement.
type synToken uint8

const (
	tokNotAtom synToken = iota
	tokAtom
	tokLookbehind
	tokSetDisjunction
	tokSetDisjunctionStrings
)

// escapeCtx is where an escape appears.
type escapeCtx uint8

const (
	escNormal escapeCtx = iota
	escClass
	escClassSet
	escStringDisjunction
)

// parenKind is an open group's kind.
type parenKind uint8

const (
	parenSubpattern parenKind = iota
	parenAssertion
	parenLookbehind
)

// itemKind is what an escape denotes.
type itemKind uint8

const (
	itemOther itemKind = iota
	itemChar
	itemClass
)

// synItem is an escape's meaning: a character, a class (with strings, or
// not), or something else.
type synItem struct {
	kind    itemKind
	c       uint32
	strings bool
}

// synNames tracks group names by alternative, so a name may repeat only in
// alternatives that cannot both participate. Sets are union-find nodes.
type synNames struct {
	all     map[string]int
	joined  []int
	current []bool
	open    []synOpen
}

// synOpen is an open group: its current alternative's set and the sets of
// its finished alternatives.
type synOpen struct {
	at      int
	earlier []int
}

func newSynNames() *synNames {
	return &synNames{all: map[string]int{}, joined: []int{0}, current: []bool{true}, open: []synOpen{{}}}
}

func (n *synNames) set() int {
	n.joined = append(n.joined, len(n.joined))
	n.current = append(n.current, true)
	return len(n.joined) - 1
}

func (n *synNames) whole(set int) int {
	for n.joined[set] != set {
		n.joined[set] = n.joined[n.joined[set]]
		set = n.joined[set]
	}
	return set
}

func (n *synNames) nextAlternative() {
	// Start a fresh set and retire the finished alternative's.
	next := n.set()
	o := &n.open[len(n.open)-1]
	done := o.at
	o.at = next
	o.earlier = append(o.earlier, done)
	n.current[n.whole(done)] = false
}

func (n *synNames) push() {
	at := n.set()
	n.open = append(n.open, synOpen{at: at})
}

func (n *synNames) pop() {
	// Merge the closed group's alternatives into the enclosing set.
	if len(n.open) < 2 {
		return
	}
	top := n.open[len(n.open)-1]
	n.open = n.open[:len(n.open)-1]
	sets := append(top.earlier, top.at)
	outer := n.whole(n.open[len(n.open)-1].at)
	for _, s := range sets {
		n.joined[n.whole(s)] = outer
	}
}

func (n *synNames) add(name string) bool {
	if last, ok := n.all[name]; ok && n.current[n.whole(last)] {
		return false
	}
	n.all[name] = n.open[len(n.open)-1].at
	return true
}

// synParser holds the state of one check.
type synParser struct {
	data                []uint32
	i                   int
	mode                syntaxMode
	err                 string
	backReferenceLimit  uint32
	subpatterns         uint32
	maxBackReference    uint32
	captures            uint32
	namedForwardAllowed bool
	kIdentitySeen       bool
	parens              []parenKind
	names               *synNames
	forwardNames        map[string]bool
	properties          map[string]propertyResult
}

// propertyResult caches a property expression: whether it is known and
// whether it names strings.
type propertyResult struct{ known, strings bool }

// checkSyntax returns the first early error of units, a pattern's UTF-16
// code units, under mode, or "" when it has none.
func checkSyntax(units []uint32, mode syntaxMode) string {
	// Scan the tokens, then check the references they made.
	if len(units) > maxPattern {
		return synPatternTooLarge
	}
	p := &synParser{
		data:                units,
		mode:                mode,
		backReferenceLimit:  noLimit,
		namedForwardAllowed: true,
		names:               newSynNames(),
		forwardNames:        map[string]bool{},
		properties:          map[string]propertyResult{},
	}
	p.tokens()
	if p.err == "" {
		p.illegalReferences()
	}
	return p.err
}

func (p *synParser) fail(msg string) { p.err = msg }

func (p *synParser) failed() bool { return p.err != "" }

func (p *synParser) unicodeMode() bool { return p.mode != modeLegacy }

func (p *synParser) atEnd() bool { return p.i >= len(p.data) }

func (p *synParser) peek() uint32 {
	if p.i < len(p.data) {
		return p.data[p.i]
	}
	return 0
}

func (p *synParser) peekIsDigit() bool { return !p.atEnd() && isASCIIDigit(p.peek()) }

func (p *synParser) consume() uint32 {
	c := p.peek()
	p.i++
	return c
}

func (p *synParser) tryConsume(c byte) bool {
	if !p.atEnd() && p.peek() == uint32(c) {
		p.i++
		return true
	}
	return false
}

// consumeNumber reads decimal digits, saturating to the largest uint64.
func (p *synParser) consumeNumber() uint64 {
	// Accumulate digits, noting overflow.
	var n uint64
	overflow := false
	for p.peekIsDigit() {
		d := uint64(p.consume() - '0')
		if n > (^uint64(0)-d)/10 {
			overflow = true
			continue
		}
		n = n*10 + d
	}
	if overflow {
		return ^uint64(0)
	}
	return n
}

func (p *synParser) tryConsumeHex(count int) uint32 {
	start := p.i
	var n uint32
	for k := 0; k < count; k++ {
		d, ok := hexDigit(p.peek())
		if !ok || p.atEnd() {
			p.i = start
			return noChar
		}
		p.i++
		n = n<<4 | d
	}
	return n
}

func (p *synParser) consumePossiblePair(groupName bool) uint32 {
	ch := p.consume()
	if ch >= 0xD800 && ch < 0xDC00 && (p.unicodeMode() || groupName) && !p.atEnd() {
		if low := p.peek(); low >= 0xDC00 && low < 0xE000 {
			p.i++
			return 0x10000 + (ch-0xD800)<<10 + low - 0xDC00
		}
	}
	return ch
}

func (p *synParser) identityEscapeError(ch uint32, ctx escapeCtx) bool {
	// Only u and v patterns restrict identity escapes to syntax characters.
	if !p.unicodeMode() {
		return false
	}
	allowed := `^$\.*+?()[]{}|/`
	if ctx == escClassSet || ctx == escStringDisjunction {
		allowed = "^$\\.*+?()[]{}|/&-!#%,:;<=>@`~"
	}
	if ch == 0 || ch < 128 && !containsByte(allowed, ch) {
		p.fail(synInvalidIdentityEscape)
		return true
	}
	return false
}

// containsByte reports whether ASCII code point c occurs in s.
func containsByte(s string, c uint32) bool {
	for i := 0; i < len(s); i++ {
		if uint32(s[i]) == c {
			return true
		}
	}
	return false
}

func (p *synParser) tokens() {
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
			if p.mode == modeUnicodeSets {
				p.classSet()
			} else {
				p.characterClass()
			}
			last = tokAtom
		case ']', '}':
			if p.unicodeMode() {
				p.fail(synBracketUnmatched)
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
			start := p.i
			p.consume()
			done := false
			if p.peekIsDigit() {
				lo := p.consumeNumber()
				hi := lo
				if p.tryConsume(',') {
					hi = ^uint64(0)
					if p.peekIsDigit() {
						hi = p.consumeNumber()
					}
				}
				if p.tryConsume('}') {
					switch {
					case lo == ^uint64(0):
						p.fail(synQuantifierTooLarge)
					case lo <= hi:
						p.quantifier(last)
					default:
						p.fail(synQuantifierOutOfOrder)
					}
					last = tokNotAtom
					done = true
				}
			}
			if !done {
				if p.unicodeMode() {
					p.fail(synQuantifierIncomplete)
				} else {
					p.i = start
					p.consumePossiblePair(false)
					last = tokAtom
				}
			}
		default:
			p.consumePossiblePair(false)
			last = tokAtom
		}
		if p.failed() {
			return
		}
	}
	if len(p.parens) > 0 {
		p.fail(synMissingParentheses)
	}
}

func (p *synParser) quantifier(last synToken) {
	switch last {
	case tokAtom:
		p.tryConsume('?')
	case tokLookbehind:
		p.fail(synCantQuantifyAtom)
	default:
		p.fail(synQuantifierWithoutAtom)
	}
}

func (p *synParser) countCaptures() {
	p.captures++
	if p.captures > maxSynCaptures {
		p.fail(synTooManyCaptures)
	}
}

func (p *synParser) parenthesesBegin() {
	// Classify the group by what follows "(?" and record its kind.
	p.consume()
	kind := parenSubpattern
	nonCapturing := false
	if p.tryConsume('?') {
		if p.atEnd() {
			p.fail(synParenthesesTypeInvalid)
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
			switch {
			case p.failed():
			case ok:
				switch {
				case p.kIdentitySeen:
					p.fail(synInvalidNamedBackref)
				case p.names.add(name):
					p.countCaptures()
				default:
					p.fail(synDuplicateGroupName)
				}
			case p.tryConsume('=') || p.tryConsume('!'):
				kind = parenLookbehind
			default:
				p.fail(synInvalidGroupName)
			}
		case 'i', 'm', 's', '-':
			nonCapturing = true
			p.modifiers()
		default:
			p.fail(synParenthesesTypeInvalid)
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

func (p *synParser) modifiers() {
	// Collect the flags on each side of '-', then require a sensible set.
	var set, unset uint8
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
				p.fail(synInvalidModifier)
			}
			negated = true
			continue
		default:
			p.fail(synParenthesesTypeInvalid)
			continue
		}
		side := &set
		if negated {
			side = &unset
		}
		if *side&bit != 0 {
			p.err = synInvalidModifier
		}
		*side |= bit
	}
	if p.failed() {
		return
	}
	if set&unset != 0 || set == 0 && unset == 0 {
		p.fail(synInvalidModifier)
	}
}

func (p *synParser) parenthesesEnd() synToken {
	// Close the innermost group and report what it was.
	p.consume()
	if len(p.parens) == 0 {
		p.fail(synParenthesesUnmatched)
		return tokNotAtom
	}
	kind := p.parens[len(p.parens)-1]
	p.parens = p.parens[:len(p.parens)-1]
	p.names.pop()
	switch {
	case kind == parenLookbehind:
		return tokLookbehind
	case kind == parenSubpattern:
		return tokAtom
	case p.mode == modeLegacy:
		return tokAtom
	}
	return tokNotAtom
}

func (p *synParser) illegalReferences() {
	// Decide whether the references need a stricter reparse.
	reparse := false
	if p.maxBackReference > p.subpatterns {
		if p.unicodeMode() {
			p.fail(synInvalidBackreference)
			return
		}
		p.backReferenceLimit = p.subpatterns
		reparse = true
	}
	if p.kIdentitySeen && len(p.names.all) > 0 {
		p.fail(synInvalidNamedBackref)
		return
	}
	illegalForward := false
	if len(p.forwardNames) > 0 {
		illegalForward = len(p.names.all) == 0
		for n := range p.forwardNames {
			if _, ok := p.names.all[n]; !ok {
				illegalForward = true
			}
		}
	}
	if illegalForward {
		if p.unicodeMode() || len(p.names.all) > 0 {
			p.fail(synInvalidNamedBackref)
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
		p.parens = nil
		p.names = newSynNames()
		p.forwardNames = map[string]bool{}
		p.tokens()
	}
}

func (p *synParser) escape(ctx escapeCtx) (synToken, synItem) {
	// Consume the backslash, failing at the end of the pattern.
	p.consume()
	if p.atEnd() {
		p.fail(synEscapeUnterminated)
		return tokNotAtom, synItem{}
	}

	// Decode the escape by its character; any other is an identity escape.
	c := p.peek()
	ch := func(v uint32) (synToken, synItem) { return tokAtom, synItem{kind: itemChar, c: v} }
	other := func() (synToken, synItem) { return tokAtom, synItem{} }
	switch {
	case c == 'b':
		p.consume()
		if ctx == escNormal {
			return tokNotAtom, synItem{}
		}
		return ch(8)
	case c == 'B':
		p.consume()
		if ctx == escNormal {
			return tokNotAtom, synItem{}
		}
		p.identityEscapeError(c, ctx)
		return ch(c)
	case c == 'd' || c == 's' || c == 'w' || c == 'D' || c == 'S' || c == 'W':
		p.consume()
		if ctx == escStringDisjunction {
			return ch(c)
		}
		return tokAtom, synItem{kind: itemClass}
	case c == '0':
		p.consume()
		if !p.peekIsDigit() {
			return ch(0)
		}
		if p.unicodeMode() {
			p.fail(synInvalidOctalEscape)
			return ch(0)
		}
		return ch(p.consumeOctal(2))
	case c >= '1' && c <= '9':
		if ctx == escNormal {
			start := p.i
			n64 := p.consumeNumber()
			n := uint32(n64)
			if n64 > uint64(noLimit) {
				n = noLimit
			}
			if n <= p.backReferenceLimit {
				p.maxBackReference = max(p.maxBackReference, n)
				return other()
			}
			p.i = start
			if p.unicodeMode() {
				p.fail(synInvalidBackreference)
				return other()
			}
		}
		if p.unicodeMode() {
			p.fail(synInvalidOctalEscape)
			return other()
		}
		if p.peek() < '8' {
			return ch(p.consumeOctal(3))
		}
		return ch(p.consume())
	case c == 'f':
		p.consume()
		return ch(0x0C)
	case c == 'n':
		p.consume()
		return ch(0x0A)
	case c == 'r':
		p.consume()
		return ch(0x0D)
	case c == 't':
		p.consume()
		return ch(0x09)
	case c == 'v':
		p.consume()
		return ch(0x0B)
	case c == 'c':
		start := p.i
		p.consume()
		if !p.atEnd() {
			control := p.consume()
			if isASCIIAlpha(control) {
				return ch(control & 0x1F)
			}
			if p.unicodeMode() {
				p.fail(synInvalidControlEscape)
				return ch(0)
			}
			if ctx != escNormal && (isASCIIDigit(control) || control == '_') {
				return ch(control & 0x1F)
			}
		}
		if p.unicodeMode() {
			p.fail(synInvalidIdentityEscape)
			return ch(0)
		}
		p.i = start
		return ch('\\')
	case c == 'x':
		p.consume()
		x := p.tryConsumeHex(2)
		if x == noChar {
			p.identityEscapeError('x', ctx)
			return ch('x')
		}
		return ch(x)
	case c == 'k':
		p.consume()
		start := p.i
		if ctx == escNormal && p.tryConsume('<') {
			name, ok := p.groupName()
			if p.failed() {
				return other()
			}
			if ok {
				if _, known := p.names.all[name]; known {
					return other()
				}
				if p.namedForwardAllowed {
					p.forwardNames[name] = true
					return other()
				}
			}
		}
		p.i = start
		if !p.identityEscapeError('k', ctx) {
			p.kIdentitySeen = true
		}
		return ch('k')
	case c == 'p' || c == 'P':
		e := p.consume()
		if p.mode == modeLegacy || ctx == escStringDisjunction {
			p.identityEscapeError(e, ctx)
			return ch(e)
		}
		if !p.atEnd() && p.peek() == '{' {
			p.consume()
			strings, ok := p.propertyExpression()
			if !ok {
				return other()
			}
			if e == 'P' && strings {
				p.fail(synNegatedClassHasStrings)
				return other()
			}
			return tokAtom, synItem{kind: itemClass, strings: strings}
		}
		p.fail(synInvalidProperty)
		return other()
	case c == 'q':
		e := p.consume()
		if ctx == escClassSet {
			if !p.atEnd() && p.peek() == '{' {
				if p.stringDisjunction() {
					return tokSetDisjunctionStrings, synItem{}
				}
				return tokSetDisjunction, synItem{}
			}
			p.fail(synInvalidProperty)
		}
		p.identityEscapeError(e, ctx)
		return ch(e)
	case c == 'u':
		cp := p.unicodeEscape(false)
		if p.failed() {
			return other()
		}
		if cp == noChar {
			return ch('u')
		}
		return ch(cp)
	}
	if c == '-' && p.unicodeMode() && ctx != escNormal {
		return ch(p.consume())
	}
	if p.identityEscapeError(c, ctx) {
		return other()
	}
	return ch(p.consume())
}

func (p *synParser) consumeOctal(count int) uint32 {
	var v uint32
	for k := 0; k < count; k++ {
		if v >= 32 || p.atEnd() || p.peek() < '0' || p.peek() > '7' {
			break
		}
		v = v*8 + p.consume() - '0'
	}
	return v
}

func (p *synParser) unicodeEscape(groupName bool) uint32 {
	// Read \u{...} or \uXXXX, pairing surrogates where allowed.
	unicode := p.unicodeMode() || groupName
	if !p.tryConsume('u') || p.atEnd() {
		if unicode {
			p.fail(synInvalidUnicodeEscape)
		}
		return noChar
	}
	if unicode && p.tryConsume('{') {
		var cp uint32
		for {
			d, ok := hexDigit(p.peek())
			if p.atEnd() || !ok {
				p.fail(synInvalidCodePointEscape)
				return noChar
			}
			p.consume()
			cp = cp<<4 | d
			if cp > codePointMax {
				p.fail(synInvalidCodePointEscape)
				return noChar
			}
			if p.atEnd() || p.peek() == '}' {
				break
			}
		}
		if !p.tryConsume('}') {
			p.fail(synInvalidCodePointEscape)
			return noChar
		}
		return cp
	}
	unit := p.tryConsumeHex(4)
	if unit == noChar {
		if unicode {
			p.fail(synInvalidUnicodeEscape)
		}
		return noChar
	}
	if unit >= 0xD800 && unit < 0xDC00 && unicode && len(p.data)-p.i >= 6 && p.peek() == '\\' {
		start := p.i
		p.consume()
		if p.tryConsume('u') {
			if low := p.tryConsumeHex(4); low >= 0xDC00 && low < 0xE000 {
				return 0x10000 + (unit-0xD800)<<10 + low - 0xDC00
			}
		}
		p.i = start
	}
	return unit
}

func (p *synParser) identifierChar() uint32 {
	if p.tryConsume('\\') {
		return p.unicodeEscape(true)
	}
	return p.consumePossiblePair(true)
}

// Identifier sets as psychoscript asks regress for them: \p{L} to start,
// and [\p{L}\p{Mn}\p{Mc}\p{Nd}\p{Pc}] to continue. They are built on the
// first non-ASCII identifier rather than at package init, which every
// program importing the engine would pay for.
var (
	synIDStart    = sync.OnceValue(func() cpSet { return setOf(unicode.L) })
	synIDContinue = sync.OnceValue(func() cpSet {
		return setOf(unicode.L, unicode.Mn, unicode.Mc, unicode.Nd, unicode.Pc)
	})
)

func isSynIdentifier(ch uint32, start bool) bool {
	// Test ASCII directly and the rest against the identifier sets.
	if ch < 128 {
		return isASCIIAlpha(ch) || ch == '_' || ch == '$' || !start && isASCIIDigit(ch)
	}
	if ch == noChar {
		return false
	}
	if !start && (ch == 0x200C || ch == 0x200D) {
		return true
	}
	if !isChar(ch) {
		return false
	}
	if start {
		return synIDStart().contains(ch)
	}
	return synIDContinue().contains(ch)
}

// groupName reads a name through its '>', restoring the input and
// returning ok false when the name is malformed.
func (p *synParser) groupName() (string, bool) {
	// Read an identifier start, then parts up to '>'.
	if p.atEnd() {
		return "", false
	}
	start := p.i
	ch := p.identifierChar()
	if isSynIdentifier(ch, true) {
		name := []rune{rune(ch)}
		for !p.atEnd() {
			ch := p.identifierChar()
			if ch == '>' {
				return string(name), true
			}
			if !isSynIdentifier(ch, false) {
				break
			}
			name = append(name, rune(ch))
		}
	}
	p.i = start
	return "", false
}

// isStringProperty reports whether name is a property of strings, which v
// mode allows.
func isStringProperty(name string) bool {
	switch name {
	case "Basic_Emoji", "Emoji_Keycap_Sequence", "RGI_Emoji_Modifier_Sequence",
		"RGI_Emoji_Flag_Sequence", "RGI_Emoji_Tag_Sequence", "RGI_Emoji_ZWJ_Sequence",
		"RGI_Emoji":
		return true
	}
	return false
}

// lookupSynProperty resolves expression as psychoscript does, by compiling
// \p{expression} in mode.
func lookupSynProperty(expression string, mode syntaxMode) propertyResult {
	var cps []uint32
	for _, r := range `\p{` + expression + `}` {
		cps = append(cps, uint32(r))
	}
	if _, err := parsePattern(cps, parseFlags{unicode: mode == modeUnicode, unicodeSets: mode == modeUnicodeSets}); err != nil {
		return propertyResult{}
	}
	return propertyResult{known: true, strings: mode == modeUnicodeSets && isStringProperty(expression)}
}

// propertyExpression reads a property expression after "{", reporting
// whether it names strings.
func (p *synParser) propertyExpression() (bool, bool) {
	// Collect the expression to '}' and look it up once per pattern.
	ok := func(c uint32) bool { return isASCIIAlpha(c) || isASCIIDigit(c) || c == '_' || c == '=' }
	if p.atEnd() || !ok(p.peek()) {
		p.fail(synInvalidProperty)
		return false, false
	}
	text := []byte{byte(p.consume())}
	equals, errs := false, false
	for !p.atEnd() {
		c := p.consume()
		if c == '}' {
			if errs {
				break
			}
			found, cached := p.properties[string(text)]
			if !cached {
				found = lookupSynProperty(string(text), p.mode)
				p.properties[string(text)] = found
			}
			if !found.known {
				p.fail(synInvalidProperty)
			}
			return found.strings, found.known
		}
		switch {
		case c == '=':
			if equals {
				errs = true
			}
			equals = true
			text = append(text, '=')
		case !ok(c):
			errs = true
		default:
			text = append(text, byte(c))
		}
	}
	p.fail(synInvalidProperty)
	return false, false
}

// classState tracks ranges in a legacy or u-mode class.
type classState uint8

const (
	clsEmpty classState = iota
	clsCached
	clsCachedHyphen
	clsAfterClass
	clsAfterClassHyphen
)

func (p *synParser) characterClass() {
	// Track ranges until ']' closes the class.
	p.consume()
	p.tryConsume('^')
	unicode := p.mode == modeUnicode
	state := clsEmpty
	var cached uint32
	for !p.atEnd() {
		var item synItem
		switch p.peek() {
		case ']':
			p.consume()
			return
		case '\\':
			_, item = p.escape(escClass)
		default:
			c := p.consumePossiblePair(false)
			if c == '-' && state == clsAfterClass {
				state = clsAfterClassHyphen
				continue
			}
			if c == '-' && state == clsCached {
				state = clsCachedHyphen
				continue
			}
			item = synItem{kind: itemChar, c: c}
		}
		if p.failed() {
			return
		}
		switch item.kind {
		case itemChar:
			switch state {
			case clsEmpty, clsAfterClass, clsCached:
				cached = item.c
				state = clsCached
			case clsCachedHyphen:
				if item.c < cached {
					p.fail(synClassRangeOutOfOrder)
					return
				}
				state = clsEmpty
			case clsAfterClassHyphen:
				if unicode {
					p.fail(synClassRangeInvalid)
					return
				}
				state = clsEmpty
			}
		case itemClass:
			switch state {
			case clsEmpty, clsAfterClass, clsCached:
				state = clsAfterClass
			default:
				if unicode {
					p.fail(synClassRangeInvalid)
					return
				}
				state = clsEmpty
			}
		}
	}
	p.fail(synClassUnmatched)
}

func (p *synParser) classSet() {
	p.consume()
	set := &synClassSet{inverted: p.tryConsume('^')}
	for !p.atEnd() {
		switch c := p.peek(); c {
		case ']':
			p.consume()
			if set.nestedEnd(&p.err) {
				return
			}
		case '[':
			p.consume()
			set.nestedBegin(p.tryConsume('^'), &p.err)
		case '\\':
			if !set.canTakeOperand(&p.err) {
				p.fail(synInvalidClassSetOperation)
				return
			}
			token, item := p.escape(escClassSet)
			if p.failed() {
				return
			}
			switch item.kind {
			case itemChar:
				set.character(item.c, false, &p.err)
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
				p.fail(synClassUnmatched)
				return
			}
			if p.peek() == c {
				p.consume()
				if p.atEnd() || p.peek() == c {
					p.fail(synInvalidClassSetCharacter)
					return
				}
				op := setIntersection
				if c == '-' {
					op = setSubtraction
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
	p.fail(synClassUnmatched)
}

func (p *synParser) classSetChar(set *synClassSet) {
	if c := p.classSetCharacter(); c != noChar {
		set.character(c, true, &p.err)
	}
}

func (p *synParser) classSetCharacter() uint32 {
	c := p.consumePossiblePair(false)
	if c == 0 {
		p.fail(synInvalidClassSetCharacter)
		return noChar
	}
	if c < 128 {
		if containsByte("()[]{}/|", c) {
			p.fail(synInvalidClassSetCharacter)
			return noChar
		}
		if !p.atEnd() && p.peek() == c && containsByte("&!#$%*+,.:;<=>?@^`~", c) {
			p.fail(synInvalidClassSetOperation)
			return noChar
		}
	}
	return c
}

func (p *synParser) stringDisjunction() bool {
	// Read alternatives to '}', noting any longer than one character.
	p.consume()
	strings := false
	n := 0
	for !p.atEnd() {
		switch p.peek() {
		case '}':
			p.consume()
			return strings
		case '\\':
			if _, item := p.escape(escStringDisjunction); item.kind == itemChar {
				n++
			}
		case '|':
			p.consume()
			n = 0
		case '-':
			p.consume()
			p.fail(synInvalidClassSetCharacter)
			return strings
		default:
			if p.classSetCharacter() == noChar {
				return strings
			}
			n++
		}
		if n > 1 {
			strings = true
		}
		if p.failed() {
			return strings
		}
	}
	p.fail(synStringDisjunctionOpen)
	return strings
}

// setOp is a class set's operator.
type setOp uint8

const (
	setDefault setOp = iota
	setUnion
	setSubtraction
	setIntersection
)

// setState tracks the last operand of a v-mode class set.
type setState uint8

const (
	stEmpty setState = iota
	stCached
	stCachedHyphen
	stAfterClass
	stAfterClassHyphen
	stAfterRange
	stAfterOperand
	stAfterOperator
)

// synClassSet checks one v-mode class with its nested classes.
type synClassSet struct {
	state    setState
	op       setOp
	strings  bool
	inverted bool
	cached   uint32
	nesting  []synNesting
}

// synNesting saves an enclosing class while a nested one is open.
type synNesting struct {
	op                setOp
	strings, inverted bool
}

func (s *synClassSet) unionActive() bool { return s.op == setDefault || s.op == setUnion }

func (s *synClassSet) flush(err *string) {
	switch s.state {
	case stCached:
		s.state = stEmpty
	case stCachedHyphen, stAfterClassHyphen:
		*err = synInvalidClassSetCharacter
	}
}

func (s *synClassSet) unionIfDefault() {
	if s.op == setDefault {
		s.op = setUnion
	}
}

func (s *synClassSet) nestedBegin(invert bool, err *string) {
	// Save the enclosing class and start the nested one.
	s.flush(err)
	s.nesting = append(s.nesting, synNesting{s.op, s.strings, s.inverted})
	s.op = setDefault
	s.strings = false
	s.inverted = invert
}

func (s *synClassSet) nestedEnd(err *string) bool {
	// Check the closed class; the outermost one ends the set.
	s.flush(err)
	if s.inverted && s.strings {
		*err = synNegatedClassHasStrings
	}
	if len(s.nesting) == 0 {
		if s.state == stCachedHyphen || s.state == stAfterClassHyphen || s.state == stAfterOperator {
			*err = synInvalidClassSetCharacter
		}
		if s.inverted && s.strings {
			*err = synNegatedClassHasStrings
		}
		return true
	}

	// Pop the enclosing class, keeping whether the nested one has strings.
	outer := s.nesting[len(s.nesting)-1]
	s.nesting = s.nesting[:len(s.nesting)-1]
	inner := s.strings

	// Restore the enclosing class, which takes the nested one as an operand.
	s.op, s.inverted, s.strings = outer.op, outer.inverted, outer.strings
	s.state = stAfterOperand
	s.computeStrings(inner)
	return false
}

func (s *synClassSet) operator(op setOp, err *string) {
	if s.state == stEmpty || s.op != setDefault && s.op != op {
		*err = synInvalidClassSetOperation
		return
	}
	s.flush(err)
	s.op = op
	s.state = stAfterOperator
}

func (s *synClassSet) computeStrings(rhs bool) {
	switch s.op {
	case setDefault, setUnion:
		s.strings = s.strings || rhs
	case setIntersection:
		s.strings = s.strings && rhs
	}
}

func (s *synClassSet) afterOperand(err *string) {
	s.flush(err)
	s.state = stAfterOperand
}

func (s *synClassSet) canTakeOperand(err *string) bool {
	union := s.unionActive()
	switch s.state {
	case stEmpty, stAfterOperator:
		return true
	case stCached:
		if !union {
			return false
		}
		s.flush(err)
		return true
	}
	return union
}

func (s *synClassSet) character(ch uint32, hyphenIsRange bool, err *string) {
	union := s.unionActive()
	hyphen := ch == '-'
	switch s.state {
	case stAfterClass, stAfterRange, stEmpty, stAfterOperator:
		if s.state == stAfterClass && hyphenIsRange && union && hyphen {
			s.state = stAfterClassHyphen
			return
		}
		if s.state == stAfterClass || s.state == stAfterRange {
			s.unionIfDefault()
		}
		if hyphenIsRange && hyphen {
			*err = synInvalidClassSetCharacter
			return
		}
		s.cached = ch
		s.state = stCached
	case stCached:
		if !union {
			*err = synInvalidClassSetOperation
			return
		}
		if hyphen {
			s.state = stCachedHyphen
		} else {
			s.unionIfDefault()
			s.cached = ch
		}
	case stCachedHyphen:
		if ch < s.cached {
			*err = synClassRangeOutOfOrder
			return
		}
		s.unionIfDefault()
		s.state = stAfterRange
	case stAfterClassHyphen:
		*err = synClassRangeInvalid
	case stAfterOperand:
		if !union || hyphenIsRange && hyphen {
			*err = synInvalidClassSetOperation
			return
		}
		s.unionIfDefault()
		s.cached = ch
		s.state = stCached
	}
}

func (s *synClassSet) builtin(strings bool, err *string) {
	union := s.unionActive()
	switch s.state {
	case stCached, stAfterRange:
		if s.state == stCached && !union {
			*err = synInvalidClassSetOperation
			return
		}
		s.unionIfDefault()
	case stCachedHyphen, stAfterClassHyphen:
		*err = synClassRangeInvalid
		return
	case stAfterOperand:
		if !union {
			*err = synInvalidClassSetOperation
		}
	}
	s.computeStrings(strings)
	s.state = stAfterClass
}
