package compiler

import (
	"math/big"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/aperturerobotics/isojs/internal/ident"
)

// tokenKind identifies a lexical token class.
type tokenKind uint16

const (
	tokEOF tokenKind = iota
	tokIdent
	tokPrivateIdent
	tokNumber
	tokBigInt
	tokString
	tokNoSubTemplate // template without substitutions
	tokTemplateHead  // template head ending with $ {
	tokTemplateMid   // template middle }...$ {
	tokTemplateTail  // template tail }...backtick

	// Punctuators
	tokLParen        // (
	tokRParen        // )
	tokLBrace        // {
	tokRBrace        // }
	tokLBracket      // [
	tokRBracket      // ]
	tokSemi          // ;
	tokComma         // ,
	tokDot           // .
	tokSpread        // ...
	tokQuestion      // ?
	tokOptChain      // ?.
	tokColon         // :
	tokArrow         // =>
	tokAt            // @
	tokPlus          // +
	tokMinus         // -
	tokStar          // *
	tokStarStar      // **
	tokSlash         // /
	tokPercent       // %
	tokPlusPlus      // ++
	tokMinusMinus    // --
	tokBang          // !
	tokTilde         // ~
	tokAmp           // &
	tokPipe          // |
	tokCaret         // ^
	tokAmpAmp        // &&
	tokPipePipe      // ||
	tokNullish       // ??
	tokLT            // <
	tokGT            // >
	tokLE            // <=
	tokGE            // >=
	tokEq            // ==
	tokNe            // !=
	tokStrictEq      // ===
	tokStrictNe      // !==
	tokShl           // <<
	tokShr           // >>
	tokUShr          // >>>
	tokAssign        // =
	tokAddAssign     // +=
	tokSubAssign     // -=
	tokMulAssign     // *=
	tokDivAssign     // /=
	tokModAssign     // %=
	tokPowAssign     // **=
	tokShlAssign     // <<=
	tokShrAssign     // >>=
	tokUShrAssign    // >>>=
	tokAndAssign     // &=
	tokOrAssign      // |=
	tokXorAssign     // ^=
	tokLogAndAssign  // &&=
	tokLogOrAssign   // ||=
	tokNullishAssign // ??=

	// Reserved keywords
	tokBreak
	tokCase
	tokCatch
	tokClass
	tokConst
	tokContinue
	tokDebugger
	tokDefault
	tokDelete
	tokDo
	tokElse
	tokExport
	tokExtends
	tokFalse
	tokFinally
	tokFor
	tokFunction
	tokIf
	tokImport
	tokIn
	tokInstanceOf
	tokNew
	tokNull
	tokReturn
	tokSuper
	tokSwitch
	tokThis
	tokThrow
	tokTrue
	tokTry
	tokTypeof
	tokVar
	tokVoid
	tokWhile
	tokWith
)

func lookupKeyword(s string) (tokenKind, bool) {
	if len(s) < 2 || len(s) > 10 {
		return tokIdent, false
	}
	switch s {
	case "break":
		return tokBreak, true
	case "case":
		return tokCase, true
	case "catch":
		return tokCatch, true
	case "class":
		return tokClass, true
	case "const":
		return tokConst, true
	case "continue":
		return tokContinue, true
	case "debugger":
		return tokDebugger, true
	case "default":
		return tokDefault, true
	case "delete":
		return tokDelete, true
	case "do":
		return tokDo, true
	case "else":
		return tokElse, true
	case "export":
		return tokExport, true
	case "extends":
		return tokExtends, true
	case "false":
		return tokFalse, true
	case "finally":
		return tokFinally, true
	case "for":
		return tokFor, true
	case "function":
		return tokFunction, true
	case "if":
		return tokIf, true
	case "import":
		return tokImport, true
	case "in":
		return tokIn, true
	case "instanceof":
		return tokInstanceOf, true
	case "new":
		return tokNew, true
	case "null":
		return tokNull, true
	case "return":
		return tokReturn, true
	case "super":
		return tokSuper, true
	case "switch":
		return tokSwitch, true
	case "this":
		return tokThis, true
	case "throw":
		return tokThrow, true
	case "true":
		return tokTrue, true
	case "try":
		return tokTry, true
	case "typeof":
		return tokTypeof, true
	case "var":
		return tokVar, true
	case "void":
		return tokVoid, true
	case "while":
		return tokWhile, true
	case "with":
		return tokWith, true
	default:
		return tokIdent, false
	}
}

func unexpectedCharMsg(r rune) string {
	// Format the unexpected character error message in a stack buffer.
	var buf [32]byte
	b := append(buf[:0], "Unexpected character '"...)
	b = utf8.AppendRune(b, r)
	b = append(b, '\'')
	return string(b)
}

// token holds a single lexed token with its span and decoded payload.
type token struct {
	kind       tokenKind
	start      uint32
	end        uint32
	lineBefore bool
	escaped    bool
	text       string
	raw        string
	validCook  bool
	// legacy marks a legacy octal or non-octal-decimal number such as 010
	// or 08, or a string with a legacy octal escape such as "\1" or "\8";
	// strict code rejects them.
	legacy bool
	// legacyDigit marks a string whose first legacy escape is \8 or \9,
	// which strict code words as a bad escape rather than an octal one.
	legacyDigit bool
	// badEsc is the offset of the backslash of a template part's first
	// invalid escape, when validCook is false.
	badEsc uint32
	num    float64
	bigInt *big.Int
}

// lexer tokenizes JavaScript and TypeScript source text.
type lexer struct {
	src string
	pos int
	err *CompileError
	// recovered is the first error failRecovered recorded, or nil.
	recovered *CompileError
	// undetermined is the error of a # that starts no private name: oxc
	// keeps it as an undetermined token, and a parser that fails on that
	// token in an operand position takes the error into parser order.
	undetermined *CompileError
	// legacyEscape records that the string being scanned has a legacy
	// octal escape, and legacyDigit that the first one is \8 or \9.
	legacyEscape bool
	legacyDigit  bool
	// started records that a token was scanned, and first that the token
	// being scanned is the program's first, which oxc reads as starting a
	// line.
	started bool
	first   bool
	// comment is the span of the earliest complete comment scanned, which
	// commented reports; oxc names it for a Flow program.
	comment   Span
	commented bool
}

// init initializes l for src, skipping a leading UTF-8 BOM or hashbang line.
func (l *lexer) init(src string) {
	l.src = src
	if strings.HasPrefix(src, "\uFEFF") {
		l.pos = len("\uFEFF")
	}
	if strings.HasPrefix(l.src[l.pos:], "#!") {
		for l.pos < len(l.src) && l.src[l.pos] != '\n' && l.src[l.pos] != '\r' {
			l.pos++
		}
	}
}

func newLexer(src string) *lexer {
	l := &lexer{}
	l.init(src)
	return l
}

// fail records the first lexical error at byte offset at, naming the token a generic "Unexpected token" means.
func (l *lexer) fail(msg string, at int) token {
	if l.err == nil {
		if msg == "Unexpected token" {
			msg = unexpectedToken(l.src, uint32(at))
		}
		l.err = parseErrorAt(msg, uint32(at))
	}
	return token{kind: tokEOF, start: uint32(at), end: uint32(at)}
}

// failRecovered records a lexical error oxc's lexer recovers from, keeping
// the token: oxc lists such errors before every parser error.
func (l *lexer) failRecovered(msg string, at int) token {
	t := l.fail(msg, at)
	if l.recovered == nil {
		l.recovered = l.err
	}
	return t
}

// failExponent records an exponent with no digits: the character that stands
// where a digit belongs, or at the end of the source the number that began at
// start, as acorn words them.
func (l *lexer) failExponent(start int) token {
	if l.pos >= len(l.src) {
		return l.fail("Invalid number", start)
	}
	r, _ := utf8.DecodeRuneInString(l.src[l.pos:])
	return l.failRecovered(unexpectedCharMsg(r), l.pos)
}

func (l *lexer) failRaw(msg string, at int) token {
	if l.err == nil {
		off := uint32(at)
		l.err = &CompileError{
			Kind:    DiagnosticParseError,
			Message: msg,
			Offset:  &off,
		}
	}
	return token{kind: tokEOF, start: uint32(at), end: uint32(at)}
}

func isLineTerm(r rune) bool {
	return r == '\n' || r == '\r' || r == '\u2028' || r == '\u2029'
}

// lineTermAt reports whether a line terminator starts at byte i of src:
// \n, \r, or U+2028 or U+2029, which a regex literal may not contain.
func lineTermAt(src string, i int) bool {
	r, _ := utf8.DecodeRuneInString(src[i:])
	return isLineTerm(r)
}

func isHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func hexVal(b byte) int {
	switch {
	case b >= '0' && b <= '9':
		return int(b - '0')
	case b >= 'a' && b <= 'f':
		return int(b-'a') + 10
	case b >= 'A' && b <= 'F':
		return int(b-'A') + 10
	default:
		return -1
	}
}

// noteComment records the comment from start to end when it is the
// earliest scanned yet; a parser that backtracks scans a comment again.
func (l *lexer) noteComment(start, end int) {
	if !l.commented || uint32(start) < l.comment.Start {
		l.comment, l.commented = Span{Start: uint32(start), End: uint32(end)}, true
	}
}

// skipSpaceAndComments advances past whitespace and JS comments, returning whether a line terminator was crossed.
func (l *lexer) skipSpaceAndComments() bool {
	sawLine := false
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		// Handle ASCII whitespace and line terminators quickly.
		if ch == ' ' || ch == '\t' || ch == '\v' || ch == '\f' {
			l.pos++
			continue
		}
		if ch == '\n' || ch == '\r' {
			sawLine = true
			l.pos++
			continue
		}
		// Handle single-line and multi-line comments.
		if ch == '/' && l.pos+1 < len(l.src) {
			next := l.src[l.pos+1]
			if next == '/' {
				start := l.pos
				l.pos += 2
				for l.pos < len(l.src) {
					c := l.src[l.pos]
					if c < utf8.RuneSelf {
						if c == '\n' || c == '\r' {
							break
						}
						l.pos++
						continue
					}
					r, sz := utf8.DecodeRuneInString(l.src[l.pos:])
					if isLineTerm(r) {
						break
					}
					l.pos += sz
				}
				l.noteComment(start, l.pos)
				continue
			}
			if next == '*' {
				start := l.pos
				l.pos += 2
				closed := false
				for l.pos < len(l.src) {
					c := l.src[l.pos]
					if c == '*' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '/' {
						l.pos += 2
						closed = true
						break
					}
					if c < utf8.RuneSelf {
						if c == '\n' || c == '\r' {
							sawLine = true
						}
						l.pos++
						continue
					}
					r, sz := utf8.DecodeRuneInString(l.src[l.pos:])
					if isLineTerm(r) {
						sawLine = true
					}
					l.pos += sz
				}
				if !closed {
					l.fail("Unterminated comment", start)
					return sawLine
				}
				l.noteComment(start, l.pos)
				continue
			}
		}
		// Handle non-ASCII Unicode whitespace and line separators.
		if ch >= 0x80 {
			r, sz := utf8.DecodeRuneInString(l.src[l.pos:])
			if isLineTerm(r) {
				sawLine = true
				l.pos += sz
				continue
			}
			if unicode.IsSpace(r) || r == '\uFEFF' {
				l.pos += sz
				continue
			}
		}
		break
	}
	return sawLine
}

// identAfterNumber reports an identifier character or a decimal digit right
// after a numeric literal, as `0b12` or `1n2`, which oxc refuses there.
func (l *lexer) identAfterNumber() bool {
	if l.pos >= len(l.src) {
		return false
	}
	if c := l.src[l.pos]; c < utf8.RuneSelf {
		return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '$'
	}
	r, _ := utf8.DecodeRuneInString(l.src[l.pos:])
	return ident.Start(r)
}

// mayFollowArrow reports whether the remaining bytes on the current line could
// begin an arrow (`=>`) after a single identifier without a line terminator.
func (l *lexer) mayFollowArrow() bool {
	// Skip ASCII horizontal whitespace on the current line.
	i := l.pos
	for i < len(l.src) {
		c := l.src[i]
		if c == ' ' || c == '\t' || c == '\v' || c == '\f' {
			i++
			continue
		}
		break
	}

	// Match `=>` directly; defer comments and non-ASCII spaces to full lexing.
	if i >= len(l.src) {
		return false
	}
	c := l.src[i]
	if c == '=' {
		return i+1 < len(l.src) && l.src[i+1] == '>'
	}
	return c == '/' || c >= utf8.RuneSelf
}

// nextToken scans and returns the next lexical token.
func (l *lexer) nextToken() token {
	// Skip whitespace/comments, then dispatch by leading character.
	lineBefore := l.skipSpaceAndComments()
	if l.err != nil || l.pos >= len(l.src) {
		return token{kind: tokEOF, start: uint32(l.pos), end: uint32(l.pos), lineBefore: lineBefore}
	}
	start := l.pos
	ch := l.src[l.pos]
	l.first, l.started = !l.started, true

	// Dispatch identifiers, private identifiers, numbers, strings, and templates.
	if ch == '#' {
		return l.scanPrivateIdent(start, lineBefore)
	}
	if ch == '\'' || ch == '"' {
		return l.scanString(start, lineBefore)
	}
	if ch == 0x60 {
		return l.scanTemplate(start, lineBefore, true)
	}
	if (ch >= '0' && ch <= '9') || (ch == '.' && l.pos+1 < len(l.src) && l.src[l.pos+1] >= '0' && l.src[l.pos+1] <= '9') {
		return l.scanNumber(start, lineBefore)
	}
	if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_' || ch == '$' || ch == '\\' {
		return l.scanIdent(start, lineBefore)
	}
	if ch >= utf8.RuneSelf {
		r, _ := utf8.DecodeRuneInString(l.src[l.pos:])
		if ident.Start(r) {
			return l.scanIdent(start, lineBefore)
		}
	}
	return l.scanPunct(start, lineBefore)
}

func (l *lexer) scanPrivateIdent(start int, lineBefore bool) token {
	// Scan identifier body after '#' and attach '#' prefix.
	l.pos++ // skip '#'
	if l.pos >= len(l.src) {
		t := l.failRecovered("Unexpected end of input", l.pos)
		l.undetermined = l.recovered
		return t
	}
	tok := l.scanIdent(start+1, lineBefore)
	if l.err != nil {
		return tok
	}

	// Mark as private identifier spanning from '#'.
	tok.kind = tokPrivateIdent
	tok.start = uint32(start)
	tok.text = "#" + tok.text
	return tok
}

// unicodeEscapeFail says why a \u escape failed, for its caller to word.
type unicodeEscapeFail uint8

const (
	// escapeOK is no failure.
	escapeOK unicodeEscapeFail = iota
	// escapeBad is a malformed escape.
	escapeBad
	// escapeBadBraced is a malformed \u{...} escape.
	escapeBadBraced
	// escapeOutOfBounds is a well formed \u{...} escape above U+10FFFF.
	escapeOutOfBounds
)

// scanUnicodeEscape scans the \u escape at l.pos and returns its code point,
// or why it failed. It records no error.
func (l *lexer) scanUnicodeEscape() (rune, unicodeEscapeFail) {
	// Require the \u prefix of the escape.
	if l.pos+1 >= len(l.src) || l.src[l.pos] != '\\' || l.src[l.pos+1] != 'u' {
		return 0, escapeBad
	}
	l.pos += 2

	// Handle braced \u{H...} code point escape. A closed run of hex digits
	// above U+10FFFF is out of bounds; anything else malformed is bad.
	if l.pos < len(l.src) && l.src[l.pos] == '{' {
		l.pos++
		var val rune
		digits := 0
		over := false
		for l.pos < len(l.src) && l.src[l.pos] != '}' {
			v := hexVal(l.src[l.pos])
			if v < 0 {
				return 0, escapeBadBraced
			}
			if !over {
				val = (val << 4) | rune(v)
			}
			over = over || val > 0x10FFFF
			digits++
			l.pos++
		}
		if digits == 0 || l.pos >= len(l.src) {
			return 0, escapeBadBraced
		}
		l.pos++
		if over {
			return 0, escapeOutOfBounds
		}
		return val, escapeOK
	}

	// Handle fixed 4-digit \uXXXX escape.
	if l.pos+4 > len(l.src) {
		return 0, escapeBad
	}
	var val rune
	for i := 0; i < 4; i++ {
		v := hexVal(l.src[l.pos+i])
		if v < 0 {
			return 0, escapeBad
		}
		val = (val << 4) | rune(v)
	}
	l.pos += 4
	return val, escapeOK
}

// failStringEscape records a string's failed \u escape at backslash at as
// acorn words it: past the \u{ for a braced escape, past the \u otherwise.
func (l *lexer) failStringEscape(why unicodeEscapeFail, at int) {
	switch why {
	case escapeOutOfBounds:
		l.failRecovered("Code point out of bounds", at+3)
	case escapeBadBraced:
		l.failRecovered("Bad character escape sequence", at+3)
	default:
		l.failRecovered("Bad character escape sequence", at+2)
	}
}

func (l *lexer) scanIdent(start int, lineBefore bool) token {
	// Fast path plain ASCII identifiers without escapes or allocation.
	identStart := l.pos
	if identStart < len(l.src) {
		c0 := l.src[identStart]
		if c0 < utf8.RuneSelf && ((c0 >= 'a' && c0 <= 'z') || (c0 >= 'A' && c0 <= 'Z') || c0 == '_' || c0 == '$') {
			i := identStart + 1
			for i < len(l.src) {
				c := l.src[i]
				if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '$' {
					i++
					continue
				}
				break
			}
			if i == len(l.src) || (l.src[i] < utf8.RuneSelf && l.src[i] != '\\') {
				l.pos = i
				text := l.src[identStart:i]
				kind, _ := lookupKeyword(text)
				return token{
					kind:       kind,
					start:      uint32(start),
					end:        uint32(i),
					lineBefore: lineBefore,
					text:       text,
				}
			}
		}
	}

	// Start an empty identifier with no escapes seen.
	var b strings.Builder
	escaped := false
	first := true

	// Consume identifier characters and any \u escapes.
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		if ch == '\\' {
			// A malformed escape fails past its backslash; a well formed one
			// naming no identifier character fails past the escape.
			escAt := l.pos
			r, why := l.scanUnicodeEscape()
			if why != escapeOK || (r >= 0xD800 && r <= 0xDFFF) {
				return l.failRecovered("Invalid Unicode escape sequence", escAt+1)
			}
			if (first && !ident.Start(r)) || (!first && !ident.Part(r)) {
				return l.failRecovered(unexpectedCharMsg(r), l.pos)
			}
			b.WriteRune(r)
			escaped = true
			first = false
			continue
		}
		r, sz := utf8.DecodeRuneInString(l.src[l.pos:])
		if first {
			if !ident.Start(r) {
				// Only a private name reaches here: oxc keeps the # token
				// and lists the error before every parser error.
				t := l.failRecovered(unexpectedCharMsg(r), l.pos)
				l.undetermined = l.recovered
				return t
			}
			first = false
		} else if !ident.Part(r) {
			break
		}
		b.WriteRune(r)
		l.pos += sz
	}
	text := b.String()

	// An escaped keyword keeps its keyword kind and the escaped mark: it may
	// still name a property, and the parser refuses it as a keyword.
	kind, _ := lookupKeyword(text)
	return token{
		kind:       kind,
		start:      uint32(start),
		end:        uint32(l.pos),
		lineBefore: lineBefore,
		escaped:    escaped,
		text:       text,
	}
}

func (l *lexer) scanNumber(start int, lineBefore bool) token {
	// Fast path plain base-10 integer literals up to 15 digits without separators.
	if c0 := l.src[l.pos]; c0 >= '0' && c0 <= '9' {
		i := l.pos + 1
		n := uint64(c0 - '0')
		if c0 != '0' {
			limit := min(len(l.src), l.pos+15)
			for i < limit {
				c := l.src[i]
				if c < '0' || c > '9' {
					break
				}
				n = n*10 + uint64(c-'0')
				i++
			}
		}
		if i == len(l.src) {
			l.pos = i
			return token{kind: tokNumber, start: uint32(start), end: uint32(i), lineBefore: lineBefore, raw: l.src[start:i], num: float64(n)}
		}
		if next := l.src[i]; next < utf8.RuneSelf &&
			!(next >= '0' && next <= '9') &&
			!(next >= 'a' && next <= 'z') &&
			!(next >= 'A' && next <= 'Z') &&
			next != '.' && next != '_' && next != '$' {
			l.pos = i
			return token{kind: tokNumber, start: uint32(start), end: uint32(i), lineBefore: lineBefore, raw: l.src[start:i], num: float64(n)}
		}
	}

	// Start as an integer in base 10 at the current position.
	isFloat := false
	radix := 10
	digitStart := l.pos

	// A 0 followed by a digit or separator starts a legacy literal.
	if l.src[l.pos] == '0' && l.pos+1 < len(l.src) && (l.src[l.pos+1] == '_' || (l.src[l.pos+1] >= '0' && l.src[l.pos+1] <= '9')) {
		return l.scanLegacyNumber(start, lineBefore)
	}

	// Detect radix prefixes (0x, 0b, 0o).
	if l.src[l.pos] == '0' && l.pos+1 < len(l.src) {
		next := l.src[l.pos+1]
		switch next {
		case 'x', 'X':
			radix = 16
			l.pos += 2
			digitStart = l.pos
		case 'b', 'B':
			radix = 2
			l.pos += 2
			digitStart = l.pos
		case 'o', 'O':
			radix = 8
			l.pos += 2
			digitStart = l.pos
		}
	}

	// Scan integer part digits with optional numeric separators.
	scanDigits := func(base int) int {
		// Count the digits of one run, tracking the previous numeric separator.
		count := 0
		prevSep := false
		for l.pos < len(l.src) {
			c := l.src[l.pos]
			if c == '_' {
				if prevSep {
					l.failRecovered("Numeric separator must be exactly one underscore", l.pos)
					return count
				}
				if count == 0 {
					l.failRecovered("Numeric separator is not allowed at the first of digits", l.pos)
					return count
				}
				prevSep = true
				l.pos++
				continue
			}
			ok := false
			switch base {
			case 2:
				ok = c == '0' || c == '1'
			case 8:
				ok = c >= '0' && c <= '7'
			case 10:
				ok = c >= '0' && c <= '9'
			case 16:
				ok = isHexDigit(c)
			}
			if !ok {
				break
			}
			prevSep = false
			count++
			l.pos++
		}
		if prevSep {
			l.failRecovered("Numeric separator is not allowed at the last of digits", l.pos-1)
		}
		return count
	}

	// Scan the integer digits of the literal and reject radix prefixes with none.
	intDigits := scanDigits(radix)
	if l.err != nil {
		return token{kind: tokEOF, start: uint32(start), end: uint32(l.pos)}
	}
	if radix != 10 && intDigits == 0 {
		return l.fail("Expected number in radix "+strconv.Itoa(radix), l.pos)
	}

	// Scan optional fractional and exponent parts for base-10 literals.
	if radix == 10 {
		if l.pos < len(l.src) && l.src[l.pos] == '.' {
			isFloat = true
			l.pos++
			scanDigits(10)
			if l.err != nil {
				return token{kind: tokEOF, start: uint32(start), end: uint32(l.pos)}
			}
		}
		if l.pos < len(l.src) && (l.src[l.pos] == 'e' || l.src[l.pos] == 'E') {
			isFloat = true
			l.pos++
			if l.pos < len(l.src) && (l.src[l.pos] == '+' || l.src[l.pos] == '-') {
				l.pos++
			}
			// The exponent's first character must be a digit: a separator
			// there is an unexpected character, as acorn reports it.
			if l.pos < len(l.src) && l.src[l.pos] == '_' {
				return l.failExponent(start)
			}
			if scanDigits(10) == 0 {
				return l.failExponent(start)
			}
		}
	}

	// Handle BigInt 'n' suffix.
	if l.pos < len(l.src) && l.src[l.pos] == 'n' {
		if isFloat {
			return l.fail("Identifier directly after number", l.pos)
		}
		rawDigits := strings.ReplaceAll(l.src[digitStart:l.pos], "_", "")
		l.pos++
		if l.identAfterNumber() {
			return l.fail("Identifier directly after number", l.pos)
		}
		bi, ok := new(big.Int).SetString(rawDigits, radix)
		if !ok {
			return l.fail("Invalid BigInt literal", start)
		}
		if bi.BitLen() > maxBigIntBits {
			return l.failRaw("RangeError: Maximum BigInt size exceeded", start)
		}
		return token{
			kind:       tokBigInt,
			start:      uint32(start),
			end:        uint32(l.pos),
			lineBefore: lineBefore,
			raw:        l.src[start:l.pos],
			bigInt:     bi,
		}
	}

	// Reject an identifier or digit immediately following a number literal.
	if l.identAfterNumber() {
		return l.fail("Identifier directly after number", l.pos)
	}

	// Convert the literal text to a number, parsing prefixed radixes as integers.
	raw := l.src[start:l.pos]
	var val float64
	if radix == 10 {
		if !isFloat && len(raw) <= 15 {
			var n uint64
			plain := true
			for i := 0; i < len(raw); i++ {
				c := raw[i]
				if c < '0' || c > '9' {
					plain = false
					break
				}
				n = n*10 + uint64(c-'0')
			}
			if plain {
				return token{
					kind:       tokNumber,
					start:      uint32(start),
					end:        uint32(l.pos),
					lineBefore: lineBefore,
					raw:        raw,
					num:        float64(n),
				}
			}
		}
		clean := raw
		if strings.IndexByte(raw, '_') >= 0 {
			clean = strings.ReplaceAll(raw, "_", "")
		}
		val, _ = strconv.ParseFloat(clean, 64)
	} else {
		digits := strings.ReplaceAll(l.src[digitStart:l.pos], "_", "")
		bi, ok := new(big.Int).SetString(digits, radix)
		if !ok {
			return l.fail("Invalid numeric literal", start)
		}
		val, _ = new(big.Float).SetInt(bi).Float64()
	}

	return token{
		kind:       tokNumber,
		start:      uint32(start),
		end:        uint32(l.pos),
		lineBefore: lineBefore,
		raw:        raw,
		num:        val,
	}
}

// scanLegacyNumber scans a number literal at l.pos that starts with 0 and
// a digit. With only octal digits it is a legacy octal integer, 010 being 8,
// which ends at its last digit. With an 8 or 9 it is a decimal, 08 being 8,
// which may have a fraction and exponent. Neither allows numeric separators
// or a BigInt suffix.
func (l *lexer) scanLegacyNumber(start int, lineBefore bool) token {
	// Scan the integer digits, noting whether all are octal.
	octal := true
	for l.pos < len(l.src) && (l.src[l.pos] == '_' || (l.src[l.pos] >= '0' && l.src[l.pos] <= '9')) {
		if l.src[l.pos] == '_' {
			return l.failRecovered("Numeric separator is not allowed at the first of digits", l.pos)
		}
		if l.src[l.pos] >= '8' {
			octal = false
		}
		l.pos++
	}

	// A decimal one continues with a fraction and exponent.
	if !octal {
		if l.pos < len(l.src) && l.src[l.pos] == '.' {
			l.pos++
			for l.pos < len(l.src) && l.src[l.pos] >= '0' && l.src[l.pos] <= '9' {
				l.pos++
			}
		}
		if l.pos < len(l.src) && (l.src[l.pos] == 'e' || l.src[l.pos] == 'E') {
			l.pos++
			if l.pos < len(l.src) && (l.src[l.pos] == '+' || l.src[l.pos] == '-') {
				l.pos++
			}
			digits := l.pos
			for l.pos < len(l.src) && l.src[l.pos] >= '0' && l.src[l.pos] <= '9' {
				l.pos++
			}
			if l.pos == digits {
				return l.failExponent(start)
			}
		}
	}

	// No identifier, BigInt suffix or separator may follow.
	if l.pos < len(l.src) {
		if c := l.src[l.pos]; c == '_' {
			return l.failRecovered("Numeric separator is not allowed at the first of digits", l.pos)
		}
		if r, _ := utf8.DecodeRuneInString(l.src[l.pos:]); ident.Start(r) {
			return l.fail("Identifier directly after number", l.pos)
		}
	}

	// Value the digits in base 8 or 10.
	raw := l.src[start:l.pos]
	var val float64
	if octal {
		bi, _ := new(big.Int).SetString(raw[1:], 8)
		val, _ = new(big.Float).SetInt(bi).Float64()
	} else {
		val, _ = strconv.ParseFloat(raw, 64)
	}
	return token{
		kind:       tokNumber,
		start:      uint32(start),
		end:        uint32(l.pos),
		lineBefore: lineBefore,
		raw:        raw,
		num:        val,
		legacy:     true,
	}
}

func (l *lexer) scanString(start int, lineBefore bool) token {
	// Remember the opening quote and defer builder allocation until needed.
	quote := l.src[l.pos]
	l.pos++
	contentStart := l.pos
	chunkStart := contentStart
	var b strings.Builder
	hasBuilder := false
	l.legacyEscape = false
	l.legacyDigit = false

	// Flush pending literal bytes into the builder before handling a special byte.
	flush := func() {
		if !hasBuilder {
			hasBuilder = true
			if l.pos > contentStart {
				b.WriteString(l.src[contentStart:l.pos])
			}
		} else if l.pos > chunkStart {
			b.WriteString(l.src[chunkStart:l.pos])
		}
	}

	// Scan string characters and escape sequences until matching quote.
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		if ch == quote {
			text := l.src[contentStart:l.pos]
			if hasBuilder {
				if l.pos > chunkStart {
					b.WriteString(l.src[chunkStart:l.pos])
				}
				text = b.String()
			}
			l.pos++
			return token{
				kind:        tokString,
				start:       uint32(start),
				end:         uint32(l.pos),
				lineBefore:  lineBefore,
				text:        text,
				legacy:      l.legacyEscape,
				legacyDigit: l.legacyDigit,
			}
		}
		if ch == '\n' || ch == '\r' {
			return l.fail("Unterminated string constant", start)
		}
		if ch == '\\' {
			flush()
			if !l.scanEscape(&b, false) {
				return token{kind: tokEOF, start: uint32(start), end: uint32(l.pos)}
			}
			chunkStart = l.pos
			continue
		}
		if ch < utf8.RuneSelf {
			l.pos++
			continue
		}
		r, sz := utf8.DecodeRuneInString(l.src[l.pos:])
		if (r == utf8.RuneError && sz == 1) || r == 0x10FFFF || (r >= 0xD800 && r <= 0xDFFF) {
			flush()
			writeTextRune(&b, r)
			l.pos += sz
			chunkStart = l.pos
			continue
		}
		l.pos += sz
	}
	return l.fail("Unterminated string constant", start)
}

func (l *lexer) scanEscape(b *strings.Builder, inTemplate bool) bool {
	// Remember where the escape began and skip the backslash.
	escAt := l.pos
	l.pos++ // skip backslash
	if l.pos >= len(l.src) {
		l.fail("Unterminated escape sequence", escAt)
		return false
	}
	ch := l.src[l.pos]

	// Handle line continuation inside string or template.
	if ch == '\r' {
		l.pos++
		if l.pos < len(l.src) && l.src[l.pos] == '\n' {
			l.pos++
		}
		return true
	}
	if ch == '\n' {
		l.pos++
		return true
	}
	switch ch {
	case 'n':
		l.pos++
		b.WriteByte('\n')
	case 'r':
		l.pos++
		b.WriteByte('\r')
	case 't':
		l.pos++
		b.WriteByte('\t')
	case 'b':
		l.pos++
		b.WriteByte('\b')
	case 'f':
		l.pos++
		b.WriteByte('\f')
	case 'v':
		l.pos++
		b.WriteByte('\v')
	case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return l.scanLegacyEscape(b, inTemplate)
	case 'x':
		l.pos++
		if l.pos+2 > len(l.src) || !isHexDigit(l.src[l.pos]) || !isHexDigit(l.src[l.pos+1]) {
			if inTemplate {
				return false
			}
			l.failRecovered("Bad character escape sequence", escAt+2)
			return false
		}
		val := (hexVal(l.src[l.pos]) << 4) | hexVal(l.src[l.pos+1])
		l.pos += 2
		b.WriteRune(rune(val))
	case 'u':
		l.pos-- // rewind to backslash
		r, why := l.scanUnicodeEscape()
		if why != escapeOK {
			if !inTemplate {
				l.failStringEscape(why, escAt)
			}
			return false
		}
		writeTextRune(b, r)
	default:
		r, sz := utf8.DecodeRuneInString(l.src[l.pos:])
		if r == '\u2028' || r == '\u2029' {
			l.pos += sz
			return true
		}
		writeTextRune(b, r)
		l.pos += sz
	}
	return true
}

// scanLegacyEscape scans a digit escape at l.pos. \0 not followed by a
// digit is NUL. Otherwise it is a legacy escape: up to three octal digits
// valued at most 0o377, or \8 and \9 standing for themselves. A template
// has no legacy escapes, so there it reports an invalid cooked text.
func (l *lexer) scanLegacyEscape(b *strings.Builder, inTemplate bool) bool {
	// \0 alone is the one digit escape every context allows.
	d0 := l.src[l.pos]
	nextDigit := l.pos+1 < len(l.src) && l.src[l.pos+1] >= '0' && l.src[l.pos+1] <= '9'
	if d0 == '0' && !nextDigit {
		l.pos++
		b.WriteByte(0)
		return true
	}
	if inTemplate {
		l.pos++
		return false
	}
	if !l.legacyEscape {
		l.legacyDigit = d0 >= '8'
	}
	l.legacyEscape = true

	// \8 and \9 are the digits themselves.
	if d0 >= '8' {
		l.pos++
		b.WriteByte(d0)
		return true
	}

	// Read up to three octal digits, two when the first is 4 to 7.
	maxDigits := 3
	if d0 >= '4' {
		maxDigits = 2
	}
	val := 0
	for n := 0; n < maxDigits && l.pos < len(l.src) && l.src[l.pos] >= '0' && l.src[l.pos] <= '7'; n++ {
		val = val*8 + int(l.src[l.pos]-'0')
		l.pos++
	}
	b.WriteRune(rune(val))
	return true
}

// scanTemplate scans a template literal starting at backtick (isHead=true) or continuing after '}' (isHead=false).
func (l *lexer) scanTemplate(start int, lineBefore bool, isHead bool) token {
	// Skip the opening delimiter and defer builder allocation until needed.
	l.pos++ // skip backtick or '}'
	rawStart := l.pos
	chunkStart := rawStart
	var cooked strings.Builder
	hasBuilder := false
	validCook := true
	var badEsc uint32

	// Flush pending literal bytes into cooked before handling an escape or CR.
	flush := func() {
		if !hasBuilder {
			hasBuilder = true
			if l.pos > rawStart {
				cooked.WriteString(l.src[rawStart:l.pos])
			}
		} else if l.pos > chunkStart {
			cooked.WriteString(l.src[chunkStart:l.pos])
		}
	}

	// Read characters until closing backtick or template interpolation.
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		if ch == 0x60 {
			raw := normalizeTemplateRaw(l.src[rawStart:l.pos])
			text := l.src[rawStart:l.pos]
			if hasBuilder {
				if l.pos > chunkStart {
					cooked.WriteString(l.src[chunkStart:l.pos])
				}
				text = cooked.String()
			}
			l.pos++
			kind := tokTemplateTail
			if isHead {
				kind = tokNoSubTemplate
			}
			return token{
				kind:       kind,
				start:      uint32(start),
				end:        uint32(l.pos),
				lineBefore: lineBefore,
				text:       text,
				raw:        raw,
				validCook:  validCook,
				badEsc:     badEsc,
			}
		}
		if ch == '$' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '{' {
			raw := normalizeTemplateRaw(l.src[rawStart:l.pos])
			text := l.src[rawStart:l.pos]
			if hasBuilder {
				if l.pos > chunkStart {
					cooked.WriteString(l.src[chunkStart:l.pos])
				}
				text = cooked.String()
			}
			l.pos += 2
			kind := tokTemplateMid
			if isHead {
				kind = tokTemplateHead
			}
			return token{
				kind:       kind,
				start:      uint32(start),
				end:        uint32(l.pos),
				lineBefore: lineBefore,
				text:       text,
				raw:        raw,
				validCook:  validCook,
				badEsc:     badEsc,
			}
		}
		if ch == '\\' {
			flush()
			savedErr := l.err
			if !l.scanEscape(&cooked, true) {
				// acorn places a bad escape at its template element's start.
				if validCook {
					badEsc = uint32(rawStart)
				}
				validCook = false
				l.err = savedErr
			}
			chunkStart = l.pos
			continue
		}
		if ch == '\r' {
			flush()
			l.pos++
			if l.pos < len(l.src) && l.src[l.pos] == '\n' {
				l.pos++
			}
			cooked.WriteByte('\n')
			chunkStart = l.pos
			continue
		}
		if ch < utf8.RuneSelf {
			l.pos++
			continue
		}
		r, sz := utf8.DecodeRuneInString(l.src[l.pos:])
		if (r == utf8.RuneError && sz == 1) || r == 0x10FFFF || (r >= 0xD800 && r <= 0xDFFF) {
			flush()
			writeTextRune(&cooked, r)
			l.pos += sz
			chunkStart = l.pos
			continue
		}
		l.pos += sz
	}
	return l.fail("Unterminated template", start+1)
}

func normalizeTemplateRaw(s string) string {
	if strings.IndexByte(s, '\r') < 0 {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

// scanRegExp scans a regex literal starting at the opening '/' at startPos.
func (l *lexer) scanRegExp(startPos int) (pattern, flags string, end uint32, ok bool) {
	// Skip the opening slash, outside any character class.
	l.pos = startPos + 1 // skip '/'
	inClass := false
	patStart := l.pos

	// Scan pattern body until unescaped '/' outside character classes.
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		if lineTermAt(l.src, l.pos) {
			l.failRecovered("Unterminated regular expression", startPos)
			return "", "", 0, false
		}
		if ch == '\\' {
			if l.pos+1 >= len(l.src) || lineTermAt(l.src, l.pos+1) {
				l.failRecovered("Unterminated regular expression", startPos)
				return "", "", 0, false
			}
			l.pos += 2
			continue
		}
		if ch == '[' {
			inClass = true
			l.pos++
			continue
		}
		if ch == ']' {
			inClass = false
			l.pos++
			continue
		}
		if ch == '/' && !inClass {
			pattern = l.src[patStart:l.pos]
			l.pos++
			flagStart := l.pos
			for l.pos < len(l.src) {
				r, sz := utf8.DecodeRuneInString(l.src[l.pos:])
				if !ident.Part(r) {
					break
				}
				l.pos += sz
			}
			flags = l.src[flagStart:l.pos]
			if msg, atSlash := regExpFlagsError(flags); msg != "" {
				at := naiveRegExpStart(l.src[:flagStart]) + 1
				if atSlash {
					at = startPos
				}
				l.failRecovered(msg, at)
				return "", "", 0, false
			}
			return pattern, flags, uint32(l.pos), true
		}
		l.pos++
	}
	l.failRecovered("Unterminated regular expression", startPos)
	return "", "", 0, false
}

// naiveRegExpStart finds the slash psychoscript takes as a literal's start
// when it places a flag error: the last unescaped slash before the closing
// one, which is inside a class like /[/]/ rather than the opening slash.
func naiveRegExpStart(before string) int {
	closing := max(strings.LastIndexByte(before, '/'), 0)
	for i := closing - 1; i >= 0; i-- {
		if before[i] == '/' && (i == 0 || before[i-1] != '\\') {
			return i
		}
	}
	return closing
}

// regExpFlagsError words what is wrong with a literal's flags as acorn does,
// or returns "" when they are a unique subset of dgimsuvy without both u and
// v. atSlash places the failure at the opening slash rather than past it.
func regExpFlagsError(flags string) (msg string, atSlash bool) {
	if !validRegExpFlags(flags) {
		for i := 0; i < len(flags); i++ {
			if !strings.ContainsRune("dgimsuvy", rune(flags[i])) {
				return "Invalid regular expression flag", false
			}
			if strings.IndexByte(flags[:i], flags[i]) >= 0 {
				return "Duplicate regular expression flag", false
			}
		}
		return "The 'u' and 'v' regular expression flags cannot be enabled at the same time", true
	}
	return "", false
}

// validRegExpFlags validates ECMAScript regular expression flags (unique subset of dgimsuvy, not both u and v).
func validRegExpFlags(flags string) bool {
	var seen uint8
	for i := 0; i < len(flags); i++ {
		var bit uint8
		switch flags[i] {
		case 'd':
			bit = 1 << 0
		case 'g':
			bit = 1 << 1
		case 'i':
			bit = 1 << 2
		case 'm':
			bit = 1 << 3
		case 's':
			bit = 1 << 4
		case 'u':
			bit = 1 << 5
		case 'v':
			bit = 1 << 6
		case 'y':
			bit = 1 << 7
		default:
			return false
		}
		if seen&bit != 0 {
			return false
		}
		seen |= bit
	}
	// Flags 'u' and 'v' are mutually exclusive.
	return seen&((1<<5)|(1<<6)) != ((1 << 5) | (1 << 6))
}

func (l *lexer) scanPunct(start int, lineBefore bool) token {
	// Read the punctuation character and peek at the next one.
	ch := l.src[l.pos]
	l.pos++
	next := byte(0)
	if l.pos < len(l.src) {
		next = l.src[l.pos]
	}
	next2 := byte(0)
	if l.pos+1 < len(l.src) {
		next2 = l.src[l.pos+1]
	}
	makeTok := func(k tokenKind) token {
		return token{kind: k, start: uint32(start), end: uint32(l.pos), lineBefore: lineBefore}
	}

	// Match multi-character and single-character punctuators.
	switch ch {
	case '(':
		return makeTok(tokLParen)
	case ')':
		return makeTok(tokRParen)
	case '{':
		return makeTok(tokLBrace)
	case '}':
		return makeTok(tokRBrace)
	case '[':
		return makeTok(tokLBracket)
	case ']':
		return makeTok(tokRBracket)
	case ';':
		return makeTok(tokSemi)
	case ',':
		return makeTok(tokComma)
	case ':':
		return makeTok(tokColon)
	case '~':
		return makeTok(tokTilde)
	case '@':
		return makeTok(tokAt)
	case '.':
		if next == '.' && next2 == '.' {
			l.pos += 2
			return makeTok(tokSpread)
		}
		return makeTok(tokDot)
	case '?':
		if next == '.' && !(next2 >= '0' && next2 <= '9') {
			l.pos++
			return makeTok(tokOptChain)
		}
		if next == '?' {
			l.pos++
			if next2 == '=' {
				l.pos++
				return makeTok(tokNullishAssign)
			}
			return makeTok(tokNullish)
		}
		return makeTok(tokQuestion)
	case '+':
		if next == '+' {
			l.pos++
			return makeTok(tokPlusPlus)
		}
		if next == '=' {
			l.pos++
			return makeTok(tokAddAssign)
		}
		return makeTok(tokPlus)
	case '-':
		if next == '-' {
			l.pos++
			return makeTok(tokMinusMinus)
		}
		if next == '=' {
			l.pos++
			return makeTok(tokSubAssign)
		}
		return makeTok(tokMinus)
	case '*':
		if next == '*' {
			l.pos++
			if next2 == '=' {
				l.pos++
				return makeTok(tokPowAssign)
			}
			return makeTok(tokStarStar)
		}
		if next == '=' {
			l.pos++
			return makeTok(tokMulAssign)
		}
		return makeTok(tokStar)
	case '/':
		if next == '=' {
			l.pos++
			return makeTok(tokDivAssign)
		}
		return makeTok(tokSlash)
	case '%':
		if next == '=' {
			l.pos++
			return makeTok(tokModAssign)
		}
		return makeTok(tokPercent)
	case '!':
		if next == '=' {
			l.pos++
			if next2 == '=' {
				l.pos++
				return makeTok(tokStrictNe)
			}
			return makeTok(tokNe)
		}
		return makeTok(tokBang)
	case '=':
		if next == '>' {
			l.pos++
			return makeTok(tokArrow)
		}
		if next == '=' {
			l.pos++
			if next2 == '=' {
				l.pos++
				return makeTok(tokStrictEq)
			}
			return makeTok(tokEq)
		}
		return makeTok(tokAssign)
	case '<':
		// oxc refuses an HTML open comment only where it starts a line;
		// elsewhere `<!--` reads as `<`, `!` and `--`.
		if strings.HasPrefix(l.src[start:], "<!--") && (lineBefore || l.first) {
			// oxc reads the rest of the line as a comment after the error.
			end := start
			for end < len(l.src) {
				r, sz := utf8.DecodeRuneInString(l.src[end:])
				if isLineTerm(r) {
					break
				}
				end += sz
			}
			l.noteComment(start, end)
			return l.fail("HTML comments are not allowed in modules", start)
		}
		if next == '=' {
			l.pos++
			return makeTok(tokLE)
		}
		if next == '<' {
			l.pos++
			if next2 == '=' {
				l.pos++
				return makeTok(tokShlAssign)
			}
			return makeTok(tokShl)
		}
		return makeTok(tokLT)
	case '>':
		if next == '=' {
			l.pos++
			return makeTok(tokGE)
		}
		if next == '>' {
			l.pos++
			if next2 == '>' {
				l.pos++
				if l.pos < len(l.src) && l.src[l.pos] == '=' {
					l.pos++
					return makeTok(tokUShrAssign)
				}
				return makeTok(tokUShr)
			}
			if next2 == '=' {
				l.pos++
				return makeTok(tokShrAssign)
			}
			return makeTok(tokShr)
		}
		return makeTok(tokGT)
	case '&':
		if next == '&' {
			l.pos++
			if next2 == '=' {
				l.pos++
				return makeTok(tokLogAndAssign)
			}
			return makeTok(tokAmpAmp)
		}
		if next == '=' {
			l.pos++
			return makeTok(tokAndAssign)
		}
		return makeTok(tokAmp)
	case '|':
		if next == '|' {
			l.pos++
			if next2 == '=' {
				l.pos++
				return makeTok(tokLogOrAssign)
			}
			return makeTok(tokPipePipe)
		}
		if next == '=' {
			l.pos++
			return makeTok(tokOrAssign)
		}
		return makeTok(tokPipe)
	case '^':
		if next == '=' {
			l.pos++
			return makeTok(tokXorAssign)
		}
		return makeTok(tokCaret)
	default:
		r, size := utf8.DecodeRuneInString(l.src[start:])
		if r == utf8.RuneError && size == 3 {
			return l.failBinary()
		}
		return l.fail(unexpectedCharMsg(r), start)
	}
}

// failBinary records oxc's error for U+FFFD where a token starts, which
// it takes for a binary file (oxc_parser lexer/unicode.rs): an error with
// no position that skips the rest of the source, so no later error is
// lexed and the parse ends there.
func (l *lexer) failBinary() token {
	// Record the error first among the lexical errors, then skip to the end.
	err := &CompileError{Kind: DiagnosticParseError, Message: parseMessage("File appears to be binary")}
	if l.err == nil {
		l.err = err
	}
	if l.recovered == nil {
		l.recovered = err
	}
	l.pos = len(l.src)
	return token{kind: tokEOF, start: uint32(l.pos), end: uint32(l.pos)}
}

// writeTextRune appends r to string literal text in the VM's encoding. A lone
// surrogate from an escape becomes the U+10FFFF mark followed by
// 0xE000+(r-0xD800), and a literal U+10FFFF is doubled, matching
// vm.EncodeLoneSurrogate. The VM pairs a marked high and low surrogate when
// it stores the text.
func writeTextRune(b *strings.Builder, r rune) {
	switch {
	case r >= 0xD800 && r <= 0xDFFF:
		b.WriteRune(0x10FFFF)
		b.WriteRune(0xE000 + (r - 0xD800))
	case r == 0x10FFFF:
		b.WriteRune(0x10FFFF)
		b.WriteRune(0x10FFFF)
	default:
		b.WriteRune(r)
	}
}
