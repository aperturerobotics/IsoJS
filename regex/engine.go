package regex

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf16"
)

// Range is a half-open [Start, End) UTF-16 code-unit span.
type Range struct {
	// Start is the offset of the first code unit in the span.
	Start int
	// End is the offset just past the last code unit in the span.
	End int
	// Valid is whether the group took part in the match; an unmatched group is not
	// valid.
	Valid bool
}

// --- AST node types ---

type nodeKind uint8

const (
	nodeEmpty nodeKind = iota
	nodeAlt
	nodeSeq
	nodeLit
	nodeDot
	nodeClass
	nodeAnchorStart
	nodeAnchorEnd
	nodeWordBound
	nodeNonWordBound
	nodeGroup
	nodeRepeat
	nodeBackref
	nodeLookaround
)

type charRange struct {
	lo, hi rune
}

type charClass struct {
	negated  bool
	ranges   []charRange
	builtins []byte // 'd','D','w','W','s','S'
}

type node struct {
	kind       nodeKind
	ch         rune
	children   []node
	cls        *charClass
	groupIdx   int // 0 for non-capturing, >=1 for capturing
	min, max   int // max == -1 means unbounded
	greedy     bool
	backref    int
	namedRef   string
	lookBehind bool
	lookNeg    bool
}

// --- Parser ---

type reParser struct {
	runes      []rune
	pos        int
	numGroups  int
	namedOrder []string
	namedMap   map[string][]int
	unicode    bool
}

func compileEngine(pattern string, ignoreCase, multiline, dotAll, fullUnicode, sticky bool) (*Regex, error) {
	// Parse the whole pattern as an alternation and require that it consumes all
	// of the input.
	p := &reParser{
		runes:    patternRunes(pattern, fullUnicode),
		namedMap: make(map[string][]int),
		unicode:  fullUnicode,
	}
	root, err := p.parseAlt()
	if err != nil {
		return nil, err
	}
	if p.pos < len(p.runes) {
		return nil, fmt.Errorf("unexpected '%c' at position %d", p.runes[p.pos], p.pos)
	}

	// Resolve named backreferences to group indices.
	if err := p.resolveNamedRefs(&root); err != nil {
		return nil, err
	}
	return &Regex{
		root:       root,
		numGroups:  p.numGroups,
		namedOrder: p.namedOrder,
		namedMap:   p.namedMap,
		ignoreCase: ignoreCase,
		multiline:  multiline,
		dotAll:     dotAll,
		unicode:    fullUnicode,
		sticky:     sticky,
	}, nil
}

// patternRunes splits a pattern into the characters it is parsed by: code points in Unicode mode, UTF-16 code units
// otherwise, so a supplementary character outside Unicode mode is two characters as in the subject.
func patternRunes(pattern string, fullUnicode bool) []rune {
	out := make([]rune, 0, len(pattern))
	for i := 0; i < len(pattern); {
		cp, size := decodeWTF8(pattern[i:])
		i += size
		if !fullUnicode && cp > 0xFFFF {
			hi, lo := utf16.EncodeRune(cp)
			out = append(out, hi, lo)
			continue
		}
		out = append(out, cp)
	}
	return out
}

func (p *reParser) resolveNamedRefs(n *node) error {
	if n.kind == nodeBackref && n.namedRef != "" {
		idxs, ok := p.namedMap[n.namedRef]
		if !ok || len(idxs) == 0 {
			return fmt.Errorf("invalid named capture referenced: %s", n.namedRef)
		}
		n.backref = idxs[0]
	}
	for i := range n.children {
		if err := p.resolveNamedRefs(&n.children[i]); err != nil {
			return err
		}
	}
	return nil
}

func (p *reParser) parseAlt() (node, error) {
	// Parse the first alternative, then each further alternative after a vertical
	// bar.
	first, err := p.parseSeq()
	if err != nil {
		return node{}, err
	}
	alts := []node{first}
	for p.pos < len(p.runes) && p.runes[p.pos] == '|' {
		p.pos++
		next, err := p.parseSeq()
		if err != nil {
			return node{}, err
		}
		alts = append(alts, next)
	}
	if len(alts) == 1 {
		return alts[0], nil
	}
	return node{kind: nodeAlt, children: alts}, nil
}

func (p *reParser) parseSeq() (node, error) {
	// Parse atoms with their quantifiers up to an alternation bar or a closing
	// parenthesis, then collapse empty and single-item sequences.
	var items []node
	for p.pos < len(p.runes) {
		c := p.runes[p.pos]
		if c == '|' || c == ')' {
			break
		}
		atom, err := p.parseAtom()
		if err != nil {
			return node{}, err
		}
		atom, err = p.parseQuantifier(atom)
		if err != nil {
			return node{}, err
		}
		items = append(items, atom)
	}
	if len(items) == 0 {
		return node{kind: nodeEmpty}, nil
	}
	if len(items) == 1 {
		return items[0], nil
	}
	return node{kind: nodeSeq, children: items}, nil
}

func (p *reParser) parseAtom() (node, error) {
	c := p.runes[p.pos]
	switch c {
	case '^':
		p.pos++
		return node{kind: nodeAnchorStart}, nil
	case '$':
		p.pos++
		return node{kind: nodeAnchorEnd}, nil
	case '.':
		p.pos++
		return node{kind: nodeDot}, nil
	case '*', '+', '?':
		return node{}, fmt.Errorf("nothing to repeat at position %d", p.pos)
	case '[':
		return p.parseClass()
	case '(':
		return p.parseGroup()
	case '\\':
		return p.parseEscape()
	default:
		p.pos++
		return node{kind: nodeLit, ch: c}, nil
	}
}

func (p *reParser) parseGroup() (node, error) {
	// Consume opening '('.
	p.pos++
	if p.pos < len(p.runes) && p.runes[p.pos] == '?' {
		p.pos++
		if p.pos >= len(p.runes) {
			return node{}, fmt.Errorf("unterminated group")
		}
		switch p.runes[p.pos] {
		case ':':
			p.pos++
			inner, err := p.parseAlt()
			if err != nil {
				return node{}, err
			}
			if err := p.expect(')'); err != nil {
				return node{}, err
			}
			return node{kind: nodeGroup, groupIdx: 0, children: []node{inner}}, nil
		case '=':
			p.pos++
			inner, err := p.parseAlt()
			if err != nil {
				return node{}, err
			}
			if err := p.expect(')'); err != nil {
				return node{}, err
			}
			return node{kind: nodeLookaround, lookBehind: false, lookNeg: false, children: []node{inner}}, nil
		case '!':
			p.pos++
			inner, err := p.parseAlt()
			if err != nil {
				return node{}, err
			}
			if err := p.expect(')'); err != nil {
				return node{}, err
			}
			return node{kind: nodeLookaround, lookBehind: false, lookNeg: true, children: []node{inner}}, nil
		case '<':
			p.pos++
			if p.pos >= len(p.runes) {
				return node{}, fmt.Errorf("unterminated group")
			}
			if p.runes[p.pos] == '=' || p.runes[p.pos] == '!' {
				neg := p.runes[p.pos] == '!'
				p.pos++
				inner, err := p.parseAlt()
				if err != nil {
					return node{}, err
				}
				if err := p.expect(')'); err != nil {
					return node{}, err
				}
				return node{kind: nodeLookaround, lookBehind: true, lookNeg: neg, children: []node{inner}}, nil
			}
			// Named capture group (?<name>...).
			nameStart := p.pos
			for p.pos < len(p.runes) && p.runes[p.pos] != '>' {
				p.pos++
			}
			if p.pos >= len(p.runes) || p.pos == nameStart {
				return node{}, fmt.Errorf("invalid capture group name")
			}
			name := string(p.runes[nameStart:p.pos])
			p.pos++ // consume '>'
			p.numGroups++
			idx := p.numGroups
			if _, exists := p.namedMap[name]; !exists {
				p.namedOrder = append(p.namedOrder, name)
			}
			p.namedMap[name] = append(p.namedMap[name], idx)
			inner, err := p.parseAlt()
			if err != nil {
				return node{}, err
			}
			if err := p.expect(')'); err != nil {
				return node{}, err
			}
			return node{kind: nodeGroup, groupIdx: idx, children: []node{inner}}, nil
		default:
			return node{}, fmt.Errorf("invalid group modifier")
		}
	}

	// Standard numbered capture group.
	p.numGroups++
	idx := p.numGroups
	inner, err := p.parseAlt()
	if err != nil {
		return node{}, err
	}
	if err := p.expect(')'); err != nil {
		return node{}, err
	}
	return node{kind: nodeGroup, groupIdx: idx, children: []node{inner}}, nil
}

func (p *reParser) expect(ch rune) error {
	if p.pos >= len(p.runes) || p.runes[p.pos] != ch {
		return fmt.Errorf("expected '%c'", ch)
	}
	p.pos++
	return nil
}

func (p *reParser) parseQuantifier(atom node) (node, error) {
	// Read a quantifier after the atom: star, plus, question mark, or a braced
	// range; a malformed brace is left unconsumed as a literal.
	if p.pos >= len(p.runes) {
		return atom, nil
	}
	var minQ, maxQ int
	hasQ := false
	switch p.runes[p.pos] {
	case '*':
		minQ, maxQ, hasQ = 0, -1, true
		p.pos++
	case '+':
		minQ, maxQ, hasQ = 1, -1, true
		p.pos++
	case '?':
		minQ, maxQ, hasQ = 0, 1, true
		p.pos++
	case '{':
		save := p.pos
		lo, hi, ok := p.tryBracedQuantifier()
		if ok {
			if hi != -1 && hi < lo {
				return node{}, fmt.Errorf("numbers out of order in {} quantifier")
			}
			minQ, maxQ, hasQ = lo, hi, true
		} else {
			p.pos = save
		}
	}
	if !hasQ {
		return atom, nil
	}

	// A trailing question mark makes the repeat lazy.
	greedy := true
	if p.pos < len(p.runes) && p.runes[p.pos] == '?' {
		greedy = false
		p.pos++
	}
	return node{kind: nodeRepeat, min: minQ, max: maxQ, greedy: greedy, children: []node{atom}}, nil
}

func (p *reParser) tryBracedQuantifier() (int, int, bool) {
	// Read the opening brace and the lower bound.
	p.pos++ // consume '{'
	lo, ok := p.readDigits()
	if !ok {
		return 0, 0, false
	}

	// A closing brace after the lower bound makes an exact count; anything but a
	// comma is not a quantifier.
	if p.pos < len(p.runes) && p.runes[p.pos] == '}' {
		p.pos++
		return lo, lo, true
	}
	if p.pos >= len(p.runes) || p.runes[p.pos] != ',' {
		return 0, 0, false
	}

	// A closing brace after the comma leaves the count unbounded above.
	p.pos++ // consume ','
	if p.pos < len(p.runes) && p.runes[p.pos] == '}' {
		p.pos++
		return lo, -1, true
	}

	// Read the upper bound and the closing brace.
	hi, ok := p.readDigits()
	if !ok || p.pos >= len(p.runes) || p.runes[p.pos] != '}' {
		return 0, 0, false
	}
	p.pos++
	return lo, hi, true
}

func (p *reParser) readDigits() (int, bool) {
	start := p.pos
	val := 0
	for p.pos < len(p.runes) && p.runes[p.pos] >= '0' && p.runes[p.pos] <= '9' {
		val = val*10 + int(p.runes[p.pos]-'0')
		p.pos++
	}
	return val, p.pos > start
}

func (p *reParser) parseEscape() (node, error) {
	// Consume the backslash and the escaped character, then build the node it
	// denotes: an assertion, a class, a backreference, or a literal.
	p.pos++ // consume '\'
	if p.pos >= len(p.runes) {
		return node{}, fmt.Errorf("\\ at end of pattern")
	}
	c := p.runes[p.pos]
	p.pos++
	switch c {
	case 'b':
		return node{kind: nodeWordBound}, nil
	case 'B':
		return node{kind: nodeNonWordBound}, nil
	case 'd', 'D', 'w', 'W', 's', 'S':
		return node{kind: nodeClass, cls: &charClass{builtins: []byte{byte(c)}}}, nil
	case 'k':
		if p.pos < len(p.runes) && p.runes[p.pos] == '<' {
			p.pos++
			start := p.pos
			for p.pos < len(p.runes) && p.runes[p.pos] != '>' {
				p.pos++
			}
			if p.pos >= len(p.runes) || p.pos == start {
				return node{}, fmt.Errorf("invalid named backreference")
			}
			name := string(p.runes[start:p.pos])
			p.pos++
			return node{kind: nodeBackref, namedRef: name}, nil
		}
		return node{kind: nodeLit, ch: 'k'}, nil
	case '1', '2', '3', '4', '5', '6', '7', '8', '9':
		num := int(c - '0')
		for p.pos < len(p.runes) && p.runes[p.pos] >= '0' && p.runes[p.pos] <= '9' {
			num = num*10 + int(p.runes[p.pos]-'0')
			p.pos++
		}
		return node{kind: nodeBackref, backref: num}, nil
	default:
		r, err := p.decodeCharEscape(c)
		if err != nil {
			return node{}, err
		}
		return node{kind: nodeLit, ch: r}, nil
	}
}

func (p *reParser) decodeCharEscape(c rune) (rune, error) {
	switch c {
	case 'n':
		return '\n', nil
	case 'r':
		return '\r', nil
	case 't':
		return '\t', nil
	case 'v':
		return '\v', nil
	case 'f':
		return '\f', nil
	case '0':
		return 0, nil
	case 'x':
		if r, ok := p.readHex(2); ok {
			return r, nil
		}
		return 'x', nil
	case 'u':
		if p.pos < len(p.runes) && p.runes[p.pos] == '{' {
			p.pos++
			start := p.pos
			var v rune
			for p.pos < len(p.runes) && p.runes[p.pos] != '}' {
				d, ok := hexDigit(p.runes[p.pos])
				if !ok {
					return 0, fmt.Errorf("invalid unicode escape")
				}
				v = v*16 + d
				if v > 0x10FFFF {
					return 0, fmt.Errorf("unicode code point out of range")
				}
				p.pos++
			}
			if p.pos >= len(p.runes) || p.pos == start {
				return 0, fmt.Errorf("unterminated unicode escape")
			}
			p.pos++
			return v, nil
		}
		if r, ok := p.readHex(4); ok {
			return r, nil
		}
		return 'u', nil
	case 'c':
		if p.pos < len(p.runes) {
			n := p.runes[p.pos]
			if (n >= 'a' && n <= 'z') || (n >= 'A' && n <= 'Z') {
				p.pos++
				return n % 32, nil
			}
		}
		return 'c', nil
	default:
		return c, nil
	}
}

func (p *reParser) readHex(count int) (rune, bool) {
	// Read count hex digits at the cursor, advancing past them only when all of
	// them are digits.
	if p.pos+count > len(p.runes) {
		return 0, false
	}
	var v rune
	for i := 0; i < count; i++ {
		d, ok := hexDigit(p.runes[p.pos+i])
		if !ok {
			return 0, false
		}
		v = v*16 + d
	}
	p.pos += count
	return v, true
}

func hexDigit(r rune) (rune, bool) {
	switch {
	case r >= '0' && r <= '9':
		return r - '0', true
	case r >= 'a' && r <= 'f':
		return r - 'a' + 10, true
	case r >= 'A' && r <= 'F':
		return r - 'A' + 10, true
	default:
		return 0, false
	}
}

func (p *reParser) parseClass() (node, error) {
	// Consume the bracket and any negation, then read members up to the closing
	// bracket, which must be present.
	p.pos++ // consume '['
	cls := &charClass{}
	if p.pos < len(p.runes) && p.runes[p.pos] == '^' {
		cls.negated = true
		p.pos++
	}
	for p.pos < len(p.runes) && p.runes[p.pos] != ']' {
		ch, builtin, err := p.parseClassAtom()
		if err != nil {
			return node{}, err
		}
		if builtin != 0 {
			cls.builtins = append(cls.builtins, builtin)
			continue
		}
		// Check for range a-z.
		if p.pos+1 < len(p.runes) && p.runes[p.pos] == '-' && p.runes[p.pos+1] != ']' {
			p.pos++ // consume '-'
			hi, hiBuiltin, err := p.parseClassAtom()
			if err != nil {
				return node{}, err
			}
			if hiBuiltin != 0 {
				cls.ranges = append(cls.ranges, charRange{lo: ch, hi: ch}, charRange{lo: '-', hi: '-'})
				cls.builtins = append(cls.builtins, hiBuiltin)
				continue
			}
			if hi < ch {
				return node{}, fmt.Errorf("range out of order in character class")
			}
			cls.ranges = append(cls.ranges, charRange{lo: ch, hi: hi})
		} else {
			cls.ranges = append(cls.ranges, charRange{lo: ch, hi: ch})
		}
	}
	if p.pos >= len(p.runes) {
		return node{}, fmt.Errorf("unterminated character class")
	}
	p.pos++ // consume ']'
	return node{kind: nodeClass, cls: cls}, nil
}

func (p *reParser) parseClassAtom() (rune, byte, error) {
	// Read one class member: a plain character, a builtin class escape, a
	// backspace escape, or a character escape.
	c := p.runes[p.pos]
	p.pos++
	if c != '\\' {
		return c, 0, nil
	}
	if p.pos >= len(p.runes) {
		return 0, 0, fmt.Errorf("\\ at end of character class")
	}
	n := p.runes[p.pos]
	p.pos++
	switch n {
	case 'd', 'D', 'w', 'W', 's', 'S':
		return 0, byte(n), nil
	case 'b':
		return '\b', 0, nil
	default:
		r, err := p.decodeCharEscape(n)
		return r, 0, err
	}
}

// --- Matcher (UTF-16 code-unit aware backtracking engine) ---

type matchCtx struct {
	re      *Regex
	units   []uint16
	caps    []Range
	steps   int
	maxStep int
}

type contFn func(pos int) (int, bool)

func (c *matchCtx) nextChar(pos int) (rune, int, bool) {
	if pos >= len(c.units) {
		return 0, 0, false
	}
	u := c.units[pos]
	if c.re.unicode && u >= 0xD800 && u <= 0xDBFF && pos+1 < len(c.units) {
		lo := c.units[pos+1]
		if lo >= 0xDC00 && lo <= 0xDFFF {
			return utf16.DecodeRune(rune(u), rune(lo)), 2, true
		}
	}
	return rune(u), 1, true
}

func (c *matchCtx) exec(n *node, pos int, cont contFn) (int, bool) {
	c.steps++
	if c.steps > c.maxStep {
		return 0, false
	}
	switch n.kind {
	case nodeEmpty:
		return cont(pos)
	case nodeLit:
		ch, width, ok := c.nextChar(pos)
		if !ok || !c.equalRune(ch, n.ch) {
			return 0, false
		}
		return cont(pos + width)
	case nodeDot:
		ch, width, ok := c.nextChar(pos)
		if !ok {
			return 0, false
		}
		if !c.re.dotAll && isLineTerminator(ch) {
			return 0, false
		}
		return cont(pos + width)
	case nodeClass:
		ch, width, ok := c.nextChar(pos)
		if !ok || !c.matchClass(n.cls, ch) {
			return 0, false
		}
		return cont(pos + width)
	case nodeAnchorStart:
		if pos == 0 || (c.re.multiline && isLineTerminator(rune(c.units[pos-1]))) {
			return cont(pos)
		}
		return 0, false
	case nodeAnchorEnd:
		if pos == len(c.units) || (c.re.multiline && isLineTerminator(rune(c.units[pos]))) {
			return cont(pos)
		}
		return 0, false
	case nodeWordBound:
		if c.isWordBoundary(pos) {
			return cont(pos)
		}
		return 0, false
	case nodeNonWordBound:
		if !c.isWordBoundary(pos) {
			return cont(pos)
		}
		return 0, false
	case nodeSeq:
		return c.execSeq(n.children, pos, cont)
	case nodeAlt:
		saved := make([]Range, len(c.caps))
		copy(saved, c.caps)
		for i := range n.children {
			copy(c.caps, saved)
			if end, ok := c.exec(&n.children[i], pos, cont); ok {
				return end, true
			}
		}
		copy(c.caps, saved)
		return 0, false
	case nodeGroup:
		if n.groupIdx == 0 {
			return c.exec(&n.children[0], pos, cont)
		}
		saved := c.caps[n.groupIdx]
		end, ok := c.exec(&n.children[0], pos, func(innerEnd int) (int, bool) {
			c.caps[n.groupIdx] = Range{Start: pos, End: innerEnd, Valid: true}
			return cont(innerEnd)
		})
		if !ok {
			c.caps[n.groupIdx] = saved
		}
		return end, ok
	case nodeRepeat:
		return c.execRepeat(&n.children[0], n.min, n.max, n.greedy, 0, pos, cont)
	case nodeBackref:
		if n.backref <= 0 || n.backref >= len(c.caps) || !c.caps[n.backref].Valid {
			return cont(pos)
		}
		ref := c.caps[n.backref]
		segLen := ref.End - ref.Start
		if pos+segLen > len(c.units) {
			return 0, false
		}
		for i := 0; i < segLen; i++ {
			if !c.equalRune(rune(c.units[pos+i]), rune(c.units[ref.Start+i])) {
				return 0, false
			}
		}
		return cont(pos + segLen)
	case nodeLookaround:
		matched := false
		if !n.lookBehind {
			_, matched = c.exec(&n.children[0], pos, func(endPos int) (int, bool) {
				return endPos, true
			})
		} else {
			// Try every start <= pos whose match ends exactly at pos.
			for start := pos; start >= 0; start-- {
				_, ok := c.exec(&n.children[0], start, func(endPos int) (int, bool) {
					return endPos, endPos == pos
				})
				if ok {
					matched = true
					break
				}
			}
		}
		if matched != n.lookNeg {
			return cont(pos)
		}
		return 0, false
	default:
		return 0, false
	}
}

func (c *matchCtx) execSeq(items []node, pos int, cont contFn) (int, bool) {
	if len(items) == 0 {
		return cont(pos)
	}
	if len(items) == 1 {
		return c.exec(&items[0], pos, cont)
	}
	return c.exec(&items[0], pos, func(nextPos int) (int, bool) {
		return c.execSeq(items[1:], nextPos, cont)
	})
}

func (c *matchCtx) execRepeat(atom *node, minQ, maxQ int, greedy bool, count, pos int, cont contFn) (int, bool) {
	// Below the minimum count the atom must match again; at the maximum count the
	// continuation runs.
	if count < minQ {
		return c.exec(atom, pos, func(nextPos int) (int, bool) {
			return c.execRepeat(atom, minQ, maxQ, greedy, count+1, nextPos, cont)
		})
	}
	if maxQ != -1 && count >= maxQ {
		return cont(pos)
	}
	if !greedy {
		if end, ok := cont(pos); ok {
			return end, true
		}
		return c.exec(atom, pos, func(nextPos int) (int, bool) {
			if nextPos == pos {
				return 0, false
			}
			return c.execRepeat(atom, minQ, maxQ, greedy, count+1, nextPos, cont)
		})
	}

	// Greedy: try matching one more repetition before falling back to cont(pos).
	saved := make([]Range, len(c.caps))
	copy(saved, c.caps)
	end, ok := c.exec(atom, pos, func(nextPos int) (int, bool) {
		// An empty iteration past the minimum fails, leaving the captures of the previous one.
		if nextPos == pos {
			return 0, false
		}
		return c.execRepeat(atom, minQ, maxQ, greedy, count+1, nextPos, cont)
	})
	if ok {
		return end, true
	}
	copy(c.caps, saved)
	return cont(pos)
}

func (c *matchCtx) equalRune(a, b rune) bool {
	if a == b {
		return true
	}
	if !c.re.ignoreCase {
		return false
	}
	return unicode.ToUpper(a) == unicode.ToUpper(b) || unicode.ToLower(a) == unicode.ToLower(b)
}

func (c *matchCtx) matchClass(cls *charClass, ch rune) bool {
	// The class matches when any builtin class or range matches, and negation
	// inverts the result.
	hit := false
	for _, b := range cls.builtins {
		if matchBuiltinClass(b, ch) {
			hit = true
			break
		}
	}
	if !hit {
		for _, r := range cls.ranges {
			if c.inRange(ch, r.lo, r.hi) {
				hit = true
				break
			}
		}
	}
	if cls.negated {
		return !hit
	}
	return hit
}

func (c *matchCtx) inRange(ch, lo, hi rune) bool {
	// Compare directly, then when ignoring case compare the upper-case forms and
	// the lower-case forms.
	if ch >= lo && ch <= hi {
		return true
	}
	if !c.re.ignoreCase {
		return false
	}
	u := unicode.ToUpper(ch)
	if u >= unicode.ToUpper(lo) && u <= unicode.ToUpper(hi) {
		return true
	}
	l := unicode.ToLower(ch)
	return l >= unicode.ToLower(lo) && l <= unicode.ToLower(hi)
}

func (c *matchCtx) isWordBoundary(pos int) bool {
	left := pos > 0 && isWordChar(rune(c.units[pos-1]))
	right := pos < len(c.units) && isWordChar(rune(c.units[pos]))
	return left != right
}

func isWordChar(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_'
}

func isLineTerminator(r rune) bool {
	return r == '\n' || r == '\r' || r == 0x2028 || r == 0x2029
}

func matchBuiltinClass(b byte, r rune) bool {
	switch b {
	case 'd':
		return r >= '0' && r <= '9'
	case 'D':
		return !(r >= '0' && r <= '9')
	case 'w':
		return isWordChar(r)
	case 'W':
		return !isWordChar(r)
	case 's':
		return strings.ContainsRune(" \t\n\v\f\r\u00a0\u1680\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u2028\u2029\u202f\u205f\u3000\ufeff", r)
	case 'S':
		return !matchBuiltinClass('s', r)
	default:
		return false
	}
}
