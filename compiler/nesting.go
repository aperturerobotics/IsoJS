package compiler

import "strings"

// backtickByte is the ASCII code for a template literal backtick delimiter.
const backtickByte byte = 0x60

// NestingBound returns a conservative upper bound on how deeply code's syntax nests,
// scanning bytes directly without parsing. Set typescript to true for TypeScript source.
func NestingBound(code string, typescript bool) int {
	return nestingBound(code, typescript, nil)
}

// nestingBound is NestingBound for a compile that cancel stops.
func nestingBound(code string, typescript bool, cancel *cancelCheck) int {
	// Initialize the scanner with a root frame for the program body.
	s := scanner{
		src:    code,
		frames: []nestFrame{newNestFrame(0, false)},
		prev:   prevStart,
		ts:     typescript,
		cancel: cancel,
	}
	s.run()

	// Fold all remaining open frames from innermost to outermost.
	child := 0
	for len(s.frames) > 0 {
		idx := len(s.frames) - 1
		f := s.frames[idx]
		s.frames = s.frames[:idx]
		if child > f.child {
			f.child = child
		}
		child = f.close()
	}
	return child
}

type nestFrame struct {
	open    byte
	tokens  int
	child   int
	best    int
	chained int
	control bool
	angles  int
}

func newNestFrame(open byte, control bool) nestFrame {
	return nestFrame{open: open, control: control}
}

func (f *nestFrame) endItem() {
	// Record the completed item's depth and reset per-item counters.
	if total := f.tokens + f.child; total > f.best {
		f.best = total
	}
	f.tokens = 0
	f.child = 0
	f.angles = 0
}

func (f *nestFrame) close() int {
	f.endItem()
	return 1 + f.best + f.chained
}

type slashKind uint8

const (
	slashRegex slashKind = iota
	slashDivision
	slashEither
)

type prevToken struct {
	slash slashKind
	ends  bool
}

var (
	prevStart       = prevToken{slash: slashRegex, ends: false}
	prevOperator    = prevStart
	prevControlHead = prevStart
	prevValue       = prevToken{slash: slashDivision, ends: true}
	prevPrefix      = prevToken{slash: slashDivision, ends: false}
	prevBrace       = prevToken{slash: slashEither, ends: true}
	prevEither      = prevToken{slash: slashEither, ends: false}
)

type scanner struct {
	src     string
	at      int
	frames  []nestFrame
	prev    prevToken
	newline bool
	control bool
	dot     bool
	ts      bool
	// cancel stops the scan once the compile's context ends.
	cancel *cancelCheck
}

func (s *scanner) run() {
	// Count a leading shebang line raw before entering the main token loop.
	if strings.HasPrefix(s.src, "#!") {
		s.raw(false)
	}

	// Scan bytes in a single pass, updating bracket frames and token context.
	for s.at < len(s.src) {
		s.cancel.step()
		b := s.src[s.at]
		switch {
		case b == '\n' || b == '\r':
			s.newline = true
			s.at++
		case b == 0xe2 && lineSeparator(s.src, s.at):
			s.newline = true
			s.at += 3
		case b == ' ' || b == '\t' || b == 0x0b || b == 0x0c:
			s.at++
		case b == '/' && s.peek(1) == '/':
			s.at = lineEnd(s.src, s.at)
		case b == '/' && s.peek(1) == '*':
			s.blockComment()
		case b == '<' && strings.HasPrefix(s.src[s.at:], "<!--"):
			s.raw(false)
		case b == '-' && strings.HasPrefix(s.src[s.at:], "-->") && (s.newline || s.prev == prevStart):
			s.raw(false)
		case b == '(' || b == '[' || b == '{':
			s.token(false)
			control := b == '(' && s.control
			s.frames = append(s.frames, newNestFrame(b, control))
			s.after(prevOperator)
			s.at++
		case b == ')' || b == ']' || b == '}':
			s.at++
			s.closeBracket(b)
		case b == ',' && s.top().angles > 0:
			s.token(false)
			s.after(prevOperator)
			s.at++
		case b == ';' || b == ',':
			s.top().endItem()
			s.after(prevOperator)
			s.at++
		case b == '\'' || b == '"':
			start := s.at
			s.token(true)
			if !s.scanString(b) {
				s.at = start
				s.raw(true)
				return
			}
			s.after(prevValue)
		case b == backtickByte:
			s.token(false)
			s.at++
			s.template()
		case b == '/':
			if !s.scanSlash() {
				return
			}
		case isASCIIDigit(b):
			s.token(true)
			s.number()
			s.after(prevValue)
		case b == '.' && isASCIIDigit(s.peek(1)):
			s.token(true)
			s.number()
			s.after(prevValue)
		case isName(b):
			s.word()
		case b == '.':
			s.token(false)
			spread := s.peek(1) == '.' || (s.at > 0 && s.src[s.at-1] == '.')
			s.after(prevOperator)
			s.dot = !spread
			s.at++
		case b == '<' && s.ts:
			s.token(false)
			s.top().angles++
			s.after(prevOperator)
			s.at++
		case b == '>' && s.ts:
			s.token(false)
			arrow := s.at > 0 && s.src[s.at-1] == '='
			if !arrow && s.top().angles > 0 {
				s.top().angles--
			}
			if arrow {
				s.after(prevOperator)
			} else {
				s.after(prevEither)
			}
			s.at++
		case b == '!' && s.ts && s.prev.slash != slashRegex:
			s.token(false)
			s.after(prevEither)
			s.at++
		case b == '+' || b == '-':
			s.token(false)
			doubled := s.at > 0 && s.src[s.at-1] == b
			if doubled {
				s.after(prevEither)
			} else {
				s.after(prevOperator)
			}
			s.at++
		case b >= 0x80 || b == '\\':
			s.token(false)
			s.after(prevEither)
			s.at++
		default:
			s.token(false)
			s.after(prevOperator)
			s.at++
		}
	}
}

func (s *scanner) blockComment() {
	// Advance past a /* ... */ comment, recording whether it spans a line break.
	rest := s.src[s.at+2:]
	idx := strings.Index(rest, "*/")
	var body string
	if idx < 0 {
		body = rest
		s.at += 2 + len(rest)
	} else {
		body = rest[:idx]
		s.at += 2 + idx + 2
	}
	if lineEnd(body, 0) < len(body) {
		s.newline = true
	}
}

func (s *scanner) scanSlash() bool {
	// Interpret '/' as regex, division, or ambiguous raw scan based on previous token.
	switch s.prev.slash {
	case slashRegex:
		start := s.at
		s.token(false)
		if !s.regex() {
			s.at = start
			s.raw(true)
			return false
		}
		s.after(prevValue)
	case slashDivision:
		s.token(false)
		s.after(prevOperator)
		s.at++
	case slashEither:
		s.raw(false)
	}
	return true
}

func (s *scanner) peek(n int) byte {
	if s.at+n >= len(s.src) {
		return 0
	}
	return s.src[s.at+n]
}

func (s *scanner) top() *nestFrame {
	return &s.frames[len(s.frames)-1]
}

func (s *scanner) token(startsStatement bool) {
	// End the current item when a line break separates statements outside TypeScript type lists.
	if s.newline && startsStatement && s.prev.ends && s.top().angles == 0 {
		s.top().endItem()
	}
	s.newline = false
	s.top().tokens++
}

func (s *scanner) after(prev prevToken) {
	s.prev = prev
	s.control = false
	s.dot = false
}

func (s *scanner) raw(toEnd bool) {
	// Determine whether the ambiguous span extends to end-of-line or end-of-source.
	line := lineEnd(s.src, s.at)
	rest := s.src[s.at:line]
	spansLines := hasUnclosedBacktick(rest) ||
		hasUnclosedBlockComment(rest) ||
		(len(rest) > 0 && rest[len(rest)-1] == '\\')
	end := line
	if toEnd || spansLines {
		end = len(s.src)
	}

	// Count every non-whitespace byte as a token and open frames on opening brackets.
	s.newline = false
	for i := s.at; i < end; i++ {
		b := s.src[i]
		if isASCIIWhitespace(b) {
			continue
		}
		s.top().tokens++
		if b == '(' || b == '[' || b == '{' {
			s.frames = append(s.frames, newNestFrame(b, false))
		}
		if b == '<' && s.ts {
			s.top().angles++
		}
	}
	s.at = end
	s.after(prevEither)
}

// hasUnclosedBacktick reports whether rest contains an odd number of unescaped
// backticks, which may open a multi-line template literal.
func hasUnclosedBacktick(rest string) bool {
	open := false
	for i := 0; i < len(rest); i++ {
		if rest[i] == '\\' {
			i++
			continue
		}
		if rest[i] == backtickByte {
			open = !open
		}
	}
	return open
}

// hasUnclosedBlockComment reports whether rest opens a /* comment without a
// matching */ on the same line.
func hasUnclosedBlockComment(rest string) bool {
	i := strings.Index(rest, "/*")
	if i < 0 {
		return false
	}
	return !strings.Contains(rest[i+2:], "*/")
}

func (s *scanner) closeBracket(b byte) {
	// Map closing delimiter to its expected opening delimiter.
	var open byte
	switch b {
	case ')':
		open = '('
	case ']':
		open = '['
	default:
		open = '{'
	}

	// Ignore mismatched closers so they cannot lower the conservative nesting bound.
	topOpen := s.top().open
	if len(s.frames) == 1 || (topOpen != open && !(topOpen == '$' && b == '}')) {
		s.token(false)
		s.after(prevEither)
		return
	}

	// Pop the matched frame, fold its depth into its parent, and update token context.
	idx := len(s.frames) - 1
	frame := s.frames[idx]
	s.frames = s.frames[:idx]
	depth := frame.close()
	parent := s.top()
	if depth > parent.child {
		parent.child = depth
	}
	switch {
	case frame.open == '$':
		s.template()
	case frame.open == '{':
		s.after(prevBrace)
	case frame.control:
		s.after(prevControlHead)
	default:
		s.after(prevValue)
	}
}

func (s *scanner) word() {
	// Consume the full ASCII identifier/keyword span.
	start := s.at
	for s.at < len(s.src) && (isName(s.src[s.at]) || isASCIIDigit(s.src[s.at])) {
		s.at++
	}
	word := s.src[start:s.at]
	member := s.dot

	// Check whether this word continues a statement across a preceding line break.
	continues := !member && (isContinuationWord(word) || (s.ts && isTSContinuationWord(word)))
	s.token(!continues)
	if word == "else" || word == "do" {
		s.top().chained++
	}

	// Classify the word's effect on subsequent '/' and line-break handling.
	prev := classifyWord(word, member, s.ts)
	control := !member && (isControlWord(word) || (s.control && word == "await"))
	s.after(prev)
	s.control = control
}

func (s *scanner) scanString(quote byte) bool {
	// Scan until the matching quote, returning false on unterminated or raw-newline strings.
	s.at++
	for s.at < len(s.src) {
		c := s.src[s.at]
		s.at++
		switch {
		case c == '\\' && strings.HasPrefix(s.src[s.at:], "\r\n"):
			s.at += 2
		case c == '\\':
			s.at++
		case c == '\n' || c == '\r':
			return false
		case c == quote:
			return true
		}
	}
	return false
}

func (s *scanner) template() {
	// Scan template text up to its closing backtick or next substitution.
	for s.at < len(s.src) {
		c := s.src[s.at]
		s.at++
		switch {
		case c == '\\':
			s.at++
		case c == backtickByte:
			s.after(prevValue)
			return
		case c == '$' && s.at < len(s.src) && s.src[s.at] == '{':
			s.at++
			s.frames = append(s.frames, newNestFrame('$', false))
			s.after(prevOperator)
			return
		}
	}
}

func (s *scanner) regex() bool {
	// Scan regex body up to an unescaped '/' outside character classes on the same line.
	s.at++
	inClass := false
	for {
		if s.at >= len(s.src) || s.src[s.at] == '\n' || s.src[s.at] == '\r' || lineSeparator(s.src, s.at) {
			return false
		}
		c := s.src[s.at]
		s.at++
		switch {
		case c == '\\':
			if s.at >= len(s.src) || s.src[s.at] == '\n' || s.src[s.at] == '\r' || lineSeparator(s.src, s.at) {
				return false
			}
			s.at++
		case c == '[':
			inClass = true
		case c == ']':
			inClass = false
		case c == '/' && !inClass:
			for s.at < len(s.src) && isName(s.src[s.at]) {
				s.at++
			}
			return true
		}
	}
}

func (s *scanner) number() {
	// Consume numeric literal characters including decimal points, underscores, and exponents.
	hex := s.peek(1) == 'x' || s.peek(1) == 'X'
	for s.at < len(s.src) {
		c := s.src[s.at]
		exponentSign := !hex && (c == '+' || c == '-') && s.at > 0 && (s.src[s.at-1] == 'e' || s.src[s.at-1] == 'E')
		if !(isASCIIAlnum(c) || c == '.' || c == '_' || exponentSign) {
			return
		}
		s.at++
	}
}

func isName(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_' || b == '$'
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func isASCIIAlnum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == 0x0c
}

func lineSeparator(src string, at int) bool {
	if at+2 >= len(src) {
		return false
	}
	return src[at] == 0xe2 && src[at+1] == 0x80 && (src[at+2] == 0xa8 || src[at+2] == 0xa9)
}

func lineEnd(src string, at int) int {
	// Find the index of the next line terminator (\n, \r, U+2028, or U+2029).
	for i := at; i < len(src); i++ {
		if src[i] == '\n' || src[i] == '\r' || lineSeparator(src, i) {
			return i
		}
	}
	return len(src)
}

func isContinuationWord(word string) bool {
	switch word {
	case "in", "instanceof", "of", "else", "catch", "finally", "while":
		return true
	default:
		return false
	}
}

func isTSContinuationWord(word string) bool {
	switch word {
	case "extends", "as", "satisfies", "is":
		return true
	default:
		return false
	}
}

func isControlWord(word string) bool {
	switch word {
	case "if", "for", "while", "with":
		return true
	default:
		return false
	}
}

func classifyWord(word string, member bool, ts bool) prevToken {
	// Property names after '.' always behave as values; otherwise classify by keyword role.
	if member {
		return prevValue
	}
	switch word {
	case "this", "null", "true", "false", "super":
		return prevValue
	case "await", "yield", "of", "let":
		return prevEither
	case "get", "set", "static", "async", "accessor":
		return prevPrefix
	case "const", "void":
		if ts {
			return prevEither
		}
		return prevOperator
	}
	if ts && isTypeWord(word) {
		return prevPrefix
	}
	if isKeyword(word) {
		return prevOperator
	}
	return prevValue
}

func isTypeWord(word string) bool {
	switch word {
	case "abstract", "as", "asserts", "infer", "is", "keyof", "readonly", "satisfies", "unique":
		return true
	default:
		return false
	}
}

func isKeyword(word string) bool {
	switch word {
	case "break", "case", "catch", "class", "const", "continue", "debugger", "default",
		"delete", "do", "else", "export", "extends", "finally", "for", "function",
		"if", "import", "in", "instanceof", "new", "return", "switch", "throw",
		"try", "typeof", "var", "void", "while", "with":
		return true
	default:
		return false
	}
}
