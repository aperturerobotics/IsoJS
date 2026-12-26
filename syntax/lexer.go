package syntax

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/aperturerobotics/isojs/internal/ident"
)

// Lexer tokenizes JavaScript and TypeScript source text on demand.
type Lexer struct {
	src    string
	pos    int
	err    string
	errPos uint32
}

// NewLexer creates a Lexer over src, skipping an optional leading hashbang line.
func NewLexer(src string) *Lexer {
	// Skip leading #! hashbang comment if present at byte 0.
	pos := 0
	if strings.HasPrefix(src, "#!") {
		for pos < len(src) && src[pos] != '\n' && src[pos] != '\r' {
			pos++
		}
	}
	return &Lexer{src: src, pos: pos}
}

// Err returns the first lexer error message and byte offset, if any.
func (l *Lexer) Err() (string, uint32, bool) {
	if l.err == "" {
		return "", 0, false
	}
	return l.err, l.errPos, true
}

func (l *Lexer) setErr(msg string, at int) {
	if l.err == "" {
		l.err = msg
		l.errPos = uint32(at)
	}
}

// Pos returns the current byte offset of the lexer.
func (l *Lexer) Pos() int {
	return l.pos
}

// SetPos rewinds or repositions the lexer to a saved byte offset.
func (l *Lexer) SetPos(pos int) {
	l.pos = pos
}

// Next scans and returns the next Token.
func (l *Lexer) Next() Token {
	// Skip whitespace and comments while tracking whether a line break occurred.
	lineBreak := l.skipWhitespaceAndComments()
	if l.pos >= len(l.src) {
		return Token{
			Kind:      TokEOF,
			Span:      Span{Start: uint32(l.pos), End: uint32(l.pos)},
			LineBreak: lineBreak,
		}
	}

	// Dispatch on the leading byte. Only treat '\' as an identifier start when
	// it introduces a Unicode escape (\u...); any other backslash falls through
	// to scanPunct so Next always consumes at least one byte.
	start := l.pos
	ch := l.src[l.pos]
	if isIdentStartASCII(ch) || (ch == '\\' && l.pos+1 < len(l.src) && l.src[l.pos+1] == 'u') {
		return l.scanIdent(start, lineBreak)
	}
	if ch >= 0x80 {
		r, _ := utf8.DecodeRuneInString(l.src[l.pos:])
		if ident.Start(r) {
			return l.scanIdent(start, lineBreak)
		}
	}

	// Dispatch numbers, strings, templates, private names and punctuation by the leading byte.
	if ch >= '0' && ch <= '9' {
		return l.scanNumber(start, lineBreak)
	}
	if ch == '"' || ch == '\'' {
		return l.scanString(start, ch, lineBreak)
	}
	if ch == 0x60 { // backtick
		return l.scanTemplate(start, true, lineBreak)
	}
	if ch == '#' {
		return l.scanPrivateIdent(start, lineBreak)
	}
	return l.scanPunct(start, lineBreak)
}

// ScanTemplateContinuation scans the remainder of a template literal after a closing '}'.
func (l *Lexer) ScanTemplateContinuation(braceStart int) Token {
	// Start scanning immediately after the closing brace of a template expression.
	l.pos = braceStart + 1
	return l.scanTemplate(braceStart, false, false)
}

// RescanRegex rescans a '/' or '/=' token at start as a RegExp literal.
func (l *Lexer) RescanRegex(start int, lineBreak bool) Token {
	// Rewind to the opening slash and scan pattern body with character-class tracking.
	l.pos = start + 1
	inClass := false
	for l.pos < len(l.src) {
		// A line terminator ends the literal unterminated, after a backslash too.
		ch := l.src[l.pos]
		if regexLineTermAt(l.src, l.pos) || (ch == '\\' && (l.pos+1 >= len(l.src) || regexLineTermAt(l.src, l.pos+1))) {
			l.setErr("Unterminated regular expression", start)
			return Token{Kind: TokIllegal, Span: Span{Start: uint32(start), End: uint32(l.pos)}, LineBreak: lineBreak}
		}
		if ch == '\\' {
			l.pos += 2
			continue
		}
		if ch == '[' {
			inClass = true
		} else if ch == ']' {
			inClass = false
		} else if ch == '/' && !inClass {
			pat := l.src[start+1 : l.pos]
			l.pos++
			flagStart := l.pos
			for l.pos < len(l.src) && isIdentPartASCII(l.src[l.pos]) {
				l.pos++
			}
			flags := l.src[flagStart:l.pos]
			return Token{
				Kind:      TokRegExp,
				Span:      Span{Start: uint32(start), End: uint32(l.pos)},
				Raw:       l.src[start:l.pos],
				RegexPat:  pat,
				RegexFlag: flags,
				LineBreak: lineBreak,
			}
		}
		l.pos++
	}
	l.setErr("Unterminated regular expression", start)
	return Token{Kind: TokIllegal, Span: Span{Start: uint32(start), End: uint32(l.pos)}, LineBreak: lineBreak}
}

func (l *Lexer) skipWhitespaceAndComments() bool {
	// Advance over whitespace, line terminators, // comments, and /* */ comments.
	lineBreak := false
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		switch ch {
		case ' ', '\t', '\v', '\f':
			l.pos++
		case '\n', '\r':
			lineBreak = true
			l.pos++
		case '/':
			if l.pos+1 < len(l.src) && l.src[l.pos+1] == '/' {
				l.pos += 2
				for l.pos < len(l.src) && l.src[l.pos] != '\n' && l.src[l.pos] != '\r' {
					l.pos++
				}
				continue
			}
			if l.pos+1 < len(l.src) && l.src[l.pos+1] == '*' {
				commentStart := l.pos
				l.pos += 2
				closed := false
				for l.pos+1 < len(l.src) {
					if l.src[l.pos] == '\n' || l.src[l.pos] == '\r' {
						lineBreak = true
					}
					if l.src[l.pos] == '*' && l.src[l.pos+1] == '/' {
						l.pos += 2
						closed = true
						break
					}
					l.pos++
				}
				if !closed {
					l.pos = len(l.src)
					l.setErr("Unterminated comment", commentStart)
				}
				continue
			}
			return lineBreak
		default:
			if ch >= 0x80 {
				r, sz := utf8.DecodeRuneInString(l.src[l.pos:])
				if r == '\u2028' || r == '\u2029' {
					lineBreak = true
					l.pos += sz
					continue
				}
				if unicode.IsSpace(r) || r == '\uFEFF' {
					l.pos += sz
					continue
				}
			}
			return lineBreak
		}
	}
	return lineBreak
}

func (l *Lexer) scanIdent(start int, lineBreak bool) Token {
	// Scan identifier characters, decoding any \uXXXX or \u{...} escapes.
	var sb strings.Builder
	escaped := false
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		if isIdentPartASCII(ch) {
			if escaped {
				sb.WriteByte(ch)
			}
			l.pos++
			continue
		}
		if ch == '\\' && l.pos+1 < len(l.src) && l.src[l.pos+1] == 'u' {
			if !escaped {
				sb.WriteString(l.src[start:l.pos])
				escaped = true
			}
			r, ok := l.scanUnicodeEscape()
			if !ok {
				l.setErr("Invalid Unicode escape sequence", l.pos)
				break
			}
			sb.WriteRune(r)
			continue
		}
		if ch >= 0x80 {
			r, sz := utf8.DecodeRuneInString(l.src[l.pos:])
			if ident.Part(r) {
				if escaped {
					sb.WriteRune(r)
				}
				l.pos += sz
				continue
			}
		}
		break
	}

	// Guarantee forward progress even if an invalid leading escape consumed no bytes.
	if l.pos == start {
		l.pos++
		return Token{
			Kind:      TokIllegal,
			Span:      Span{Start: uint32(start), End: uint32(l.pos)},
			Raw:       l.src[start:l.pos],
			Value:     l.src[start:l.pos],
			LineBreak: lineBreak,
		}
	}

	// Determine whether the scanned identifier is a keyword.
	raw := l.src[start:l.pos]
	val := raw
	if escaped {
		val = sb.String()
	}
	kind := TokIdent
	if !escaped {
		if kw, ok := lookupKeyword(val); ok {
			kind = kw
		}
	}
	return Token{
		Kind:      kind,
		Span:      Span{Start: uint32(start), End: uint32(l.pos)},
		Raw:       raw,
		Value:     val,
		LineBreak: lineBreak,
		Escaped:   escaped,
	}
}

func (l *Lexer) scanPrivateIdent(start int, lineBreak bool) Token {
	// Scan #identifier for private class elements.
	l.pos++ // skip '#'
	identStart := l.pos
	for l.pos < len(l.src) && isIdentPartASCII(l.src[l.pos]) {
		l.pos++
	}
	return Token{
		Kind:      TokPrivateIdent,
		Span:      Span{Start: uint32(start), End: uint32(l.pos)},
		Raw:       l.src[start:l.pos],
		Value:     l.src[identStart:l.pos],
		LineBreak: lineBreak,
	}
}

func (l *Lexer) scanNumber(start int, lineBreak bool) Token {
	// Scan hex, octal, binary, or decimal numeric literals (including BigInt 'n' suffix).
	isBigInt := false
	if l.src[l.pos] == '0' && l.pos+1 < len(l.src) {
		next := l.src[l.pos+1]
		switch next {
		case 'x', 'X':
			l.pos += 2
			l.scanDigits(isHexDigit)
			if l.pos < len(l.src) && l.src[l.pos] == 'n' {
				l.pos++
				isBigInt = true
			}
			return l.makeNumberTok(start, isBigInt, lineBreak)
		case 'o', 'O':
			l.pos += 2
			l.scanDigits(isOctDigit)
			if l.pos < len(l.src) && l.src[l.pos] == 'n' {
				l.pos++
				isBigInt = true
			}
			return l.makeNumberTok(start, isBigInt, lineBreak)
		case 'b', 'B':
			l.pos += 2
			l.scanDigits(isBinDigit)
			if l.pos < len(l.src) && l.src[l.pos] == 'n' {
				l.pos++
				isBigInt = true
			}
			return l.makeNumberTok(start, isBigInt, lineBreak)
		}
	}

	// Scan decimal integer, optional fractional part, and optional exponent.
	l.scanDigits(isDecDigit)
	hasDotOrExp := false
	if l.pos < len(l.src) && l.src[l.pos] == '.' {
		hasDotOrExp = true
		l.pos++
		l.scanDigits(isDecDigit)
	}
	if l.pos < len(l.src) && (l.src[l.pos] == 'e' || l.src[l.pos] == 'E') {
		hasDotOrExp = true
		l.pos++
		if l.pos < len(l.src) && (l.src[l.pos] == '+' || l.src[l.pos] == '-') {
			l.pos++
		}
		l.scanDigits(isDecDigit)
	}
	if !hasDotOrExp && l.pos < len(l.src) && l.src[l.pos] == 'n' {
		l.pos++
		isBigInt = true
	}
	return l.makeNumberTok(start, isBigInt, lineBreak)
}

func (l *Lexer) makeNumberTok(start int, isBigInt, lineBreak bool) Token {
	raw := l.src[start:l.pos]
	kind := TokNumber
	if isBigInt {
		kind = TokBigInt
	}
	return Token{
		Kind:      kind,
		Span:      Span{Start: uint32(start), End: uint32(l.pos)},
		Raw:       raw,
		Value:     raw,
		LineBreak: lineBreak,
	}
}

func (l *Lexer) scanDigits(pred func(byte) bool) {
	for l.pos < len(l.src) && (pred(l.src[l.pos]) || l.src[l.pos] == '_') {
		l.pos++
	}
}

func (l *Lexer) scanString(start int, quote byte, lineBreak bool) Token {
	// Fast path plain strings without escape sequences so Value slices l.src directly.
	l.pos++ // skip opening quote
	contentStart := l.pos
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		if ch == quote {
			val := l.src[contentStart:l.pos]
			l.pos++
			return Token{
				Kind:      TokString,
				Span:      Span{Start: uint32(start), End: uint32(l.pos)},
				Raw:       l.src[start:l.pos],
				Value:     val,
				LineBreak: lineBreak,
			}
		}
		if ch == '\n' || ch == '\r' {
			l.setErr("Unterminated string constant", start)
			return Token{Kind: TokIllegal, Span: Span{Start: uint32(start), End: uint32(l.pos)}, LineBreak: lineBreak}
		}
		if ch == '\\' {
			break
		}
		l.pos++
	}
	if l.pos >= len(l.src) {
		l.setErr("Unterminated string constant", start)
		return Token{Kind: TokIllegal, Span: Span{Start: uint32(start), End: uint32(l.pos)}, LineBreak: lineBreak}
	}

	// Decode escaped string into a builder seeded with the unescaped prefix.
	var sb strings.Builder
	sb.WriteString(l.src[contentStart:l.pos])
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		if ch == quote {
			l.pos++
			return Token{
				Kind:      TokString,
				Span:      Span{Start: uint32(start), End: uint32(l.pos)},
				Raw:       l.src[start:l.pos],
				Value:     sb.String(),
				LineBreak: lineBreak,
			}
		}
		if ch == '\n' || ch == '\r' {
			l.setErr("Unterminated string constant", start)
			return Token{Kind: TokIllegal, Span: Span{Start: uint32(start), End: uint32(l.pos)}, LineBreak: lineBreak}
		}
		if ch == '\\' {
			l.scanStringEscape(&sb, false)
			continue
		}
		sb.WriteByte(ch)
		l.pos++
	}
	l.setErr("Unterminated string constant", start)
	return Token{Kind: TokIllegal, Span: Span{Start: uint32(start), End: uint32(l.pos)}, LineBreak: lineBreak}
}

func (l *Lexer) scanTemplate(start int, isHead bool, lineBreak bool) Token {
	// Scan template literal segment up to closing backtick or interpolation start.
	if isHead {
		l.pos++ // skip opening backtick
	}
	// Fast path plain template segments without escapes or CR normalization.
	contentStart := l.pos
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		if ch == 0x60 {
			val := l.src[contentStart:l.pos]
			l.pos++
			kind := TokTemplateTail
			if isHead {
				kind = TokNoSubTemplate
			}
			return Token{
				Kind:      kind,
				Span:      Span{Start: uint32(start), End: uint32(l.pos)},
				Raw:       l.src[start:l.pos],
				Value:     val,
				RawValue:  val,
				LineBreak: lineBreak,
			}
		}
		if ch == '$' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '{' {
			val := l.src[contentStart:l.pos]
			l.pos += 2
			kind := TokTemplateMid
			if isHead {
				kind = TokTemplateHead
			}
			return Token{
				Kind:      kind,
				Span:      Span{Start: uint32(start), End: uint32(l.pos)},
				Raw:       l.src[start:l.pos],
				Value:     val,
				RawValue:  val,
				LineBreak: lineBreak,
			}
		}
		if ch == '\r' || ch == '\\' {
			break
		}
		l.pos++
	}
	var cooked, raw strings.Builder
	if l.pos > contentStart {
		prefix := l.src[contentStart:l.pos]
		cooked.WriteString(prefix)
		raw.WriteString(prefix)
	}
	invalidEscape := false
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		if ch == 0x60 { // closing backtick
			l.pos++
			kind := TokTemplateTail
			if isHead {
				kind = TokNoSubTemplate
			}
			return Token{
				Kind:      kind,
				Span:      Span{Start: uint32(start), End: uint32(l.pos)},
				Raw:       l.src[start:l.pos],
				Value:     cooked.String(),
				RawValue:  raw.String(),
				LineBreak: lineBreak,
				HasOctal:  invalidEscape,
			}
		}
		if ch == '$' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '{' {
			l.pos += 2
			kind := TokTemplateMid
			if isHead {
				kind = TokTemplateHead
			}
			return Token{
				Kind:      kind,
				Span:      Span{Start: uint32(start), End: uint32(l.pos)},
				Raw:       l.src[start:l.pos],
				Value:     cooked.String(),
				RawValue:  raw.String(),
				LineBreak: lineBreak,
				HasOctal:  invalidEscape,
			}
		}
		if ch == '\r' {
			raw.WriteByte('\n')
			cooked.WriteByte('\n')
			l.pos++
			if l.pos < len(l.src) && l.src[l.pos] == '\n' {
				l.pos++
			}
			continue
		}
		if ch == '\\' {
			escStart := l.pos
			if !l.scanStringEscape(&cooked, true) {
				invalidEscape = true
			}
			// Normalize CRLF in raw text.
			seg := strings.ReplaceAll(l.src[escStart:l.pos], "\r\n", "\n")
			seg = strings.ReplaceAll(seg, "\r", "\n")
			raw.WriteString(seg)
			continue
		}
		cooked.WriteByte(ch)
		raw.WriteByte(ch)
		l.pos++
	}
	l.setErr("Unterminated template", start)
	return Token{Kind: TokIllegal, Span: Span{Start: uint32(start), End: uint32(l.pos)}, LineBreak: lineBreak}
}

func (l *Lexer) scanStringEscape(sb *strings.Builder, isTemplate bool) bool {
	// Decode a backslash escape sequence and write it to sb; return false if invalid in templates.
	l.pos++ // skip '\'
	if l.pos >= len(l.src) {
		return false
	}
	ch := l.src[l.pos]
	l.pos++
	switch ch {
	case 'n':
		sb.WriteByte('\n')
	case 'r':
		sb.WriteByte('\r')
	case 't':
		sb.WriteByte('\t')
	case 'b':
		sb.WriteByte('\b')
	case 'f':
		sb.WriteByte('\f')
	case 'v':
		sb.WriteByte('\v')
	case '0':
		if l.pos < len(l.src) && l.src[l.pos] >= '0' && l.src[l.pos] <= '9' {
			if isTemplate {
				return false
			}
			// Legacy octal escape in strings.
			val := 0
			for i := 0; i < 2 && l.pos < len(l.src) && l.src[l.pos] >= '0' && l.src[l.pos] <= '7'; i++ {
				val = val*8 + int(l.src[l.pos]-'0')
				l.pos++
			}
			sb.WriteRune(rune(val))
		} else {
			sb.WriteByte(0)
		}
	case '\n':
		// Line continuation: emit nothing.
	case '\r':
		if l.pos < len(l.src) && l.src[l.pos] == '\n' {
			l.pos++
		}
	case 'x':
		if l.pos+2 <= len(l.src) {
			if v, err := strconv.ParseUint(l.src[l.pos:l.pos+2], 16, 8); err == nil {
				sb.WriteRune(rune(v))
				l.pos += 2
				return true
			}
		}
		return false
	case 'u':
		escStart := l.pos - 2
		l.pos = escStart
		r, ok := l.scanUnicodeEscape()
		if !ok {
			// The text after a bad \u is ordinary, a closing backtick included.
			l.pos = escStart + 2
			return false
		}
		sb.WriteRune(r)
	default:
		sb.WriteByte(ch)
	}
	return true
}

func (l *Lexer) scanUnicodeEscape() (rune, bool) {
	// Decode \uHHHH or \u{H...} starting at '\u'.
	if l.pos+2 > len(l.src) || l.src[l.pos] != '\\' || l.src[l.pos+1] != 'u' {
		return 0, false
	}
	l.pos += 2
	if l.pos < len(l.src) && l.src[l.pos] == '{' {
		l.pos++
		hexStart := l.pos
		for l.pos < len(l.src) && l.src[l.pos] != '}' {
			l.pos++
		}
		if l.pos >= len(l.src) {
			return 0, false
		}
		hexStr := l.src[hexStart:l.pos]
		l.pos++ // skip '}'
		v, err := strconv.ParseUint(hexStr, 16, 32)
		if err != nil || v > 0x10FFFF {
			return 0, false
		}
		return rune(v), true
	}
	if l.pos+4 > len(l.src) {
		return 0, false
	}
	v, err := strconv.ParseUint(l.src[l.pos:l.pos+4], 16, 16)
	if err != nil {
		return 0, false
	}
	l.pos += 4
	return rune(v), true
}

func (l *Lexer) scanPunct(start int, lineBreak bool) Token {
	// Match multi-character and single-character punctuation and operators.
	ch := l.src[l.pos]
	l.pos++
	kind := TokIllegal

	// Map each punctuation character to its token kind, extending to longer operators by lookahead.
	switch ch {
	case '(':
		kind = TokLParen
	case ')':
		kind = TokRParen
	case '{':
		kind = TokLBrace
	case '}':
		kind = TokRBrace
	case '[':
		kind = TokLBracket
	case ']':
		kind = TokRBracket
	case ';':
		kind = TokSemi
	case ',':
		kind = TokComma
	case ':':
		kind = TokColon
	case '~':
		kind = TokTilde
	case '@':
		kind = TokAt
	case '.':
		if l.pos+1 < len(l.src) && l.src[l.pos] == '.' && l.src[l.pos+1] == '.' {
			l.pos += 2
			kind = TokDotDotDot
		} else if l.pos < len(l.src) && l.src[l.pos] >= '0' && l.src[l.pos] <= '9' {
			// Leading-dot floating-point literal such as .5
			l.pos = start
			return l.scanNumber(start, lineBreak)
		} else {
			kind = TokDot
		}
	case '?':
		if l.match('?') {
			if l.match('=') {
				kind = TokQuestionQEq
			} else {
				kind = TokQuestionQ
			}
		} else if l.pos < len(l.src) && l.src[l.pos] == '.' && (l.pos+1 >= len(l.src) || l.src[l.pos+1] < '0' || l.src[l.pos+1] > '9') {
			l.pos++
			kind = TokQDot
		} else {
			kind = TokQuestion
		}
	case '+':
		if l.match('+') {
			kind = TokPlusPlus
		} else if l.match('=') {
			kind = TokPlusAssign
		} else {
			kind = TokPlus
		}
	case '-':
		if l.match('-') {
			kind = TokMinusMinus
		} else if l.match('=') {
			kind = TokMinusAssign
		} else {
			kind = TokMinus
		}
	case '*':
		if l.match('*') {
			if l.match('=') {
				kind = TokStarStarEq
			} else {
				kind = TokStarStar
			}
		} else if l.match('=') {
			kind = TokStarAssign
		} else {
			kind = TokStar
		}
	case '/':
		if l.match('=') {
			kind = TokSlashAssign
		} else {
			kind = TokSlash
		}
	case '%':
		if l.match('=') {
			kind = TokPercentEq
		} else {
			kind = TokPercent
		}
	case '<':
		if l.match('<') {
			if l.match('=') {
				kind = TokLtLtAssign
			} else {
				kind = TokLtLt
			}
		} else if l.match('=') {
			kind = TokLtEq
		} else {
			kind = TokLt
		}
	case '>':
		if l.match('>') {
			if l.match('>') {
				if l.match('=') {
					kind = TokGtGtGtAssign
				} else {
					kind = TokGtGtGt
				}
			} else if l.match('=') {
				kind = TokGtGtAssign
			} else {
				kind = TokGtGt
			}
		} else if l.match('=') {
			kind = TokGtEq
		} else {
			kind = TokGt
		}
	case '=':
		if l.match('=') {
			if l.match('=') {
				kind = TokEqEqEq
			} else {
				kind = TokEqEq
			}
		} else if l.match('>') {
			kind = TokArrow
		} else {
			kind = TokAssign
		}
	case '!':
		if l.match('=') {
			if l.match('=') {
				kind = TokBangEqEq
			} else {
				kind = TokBangEq
			}
		} else {
			kind = TokBang
		}
	case '&':
		if l.match('&') {
			if l.match('=') {
				kind = TokAmpAmpEq
			} else {
				kind = TokAmpAmp
			}
		} else if l.match('=') {
			kind = TokAmpAssign
		} else {
			kind = TokAmp
		}
	case '|':
		if l.match('|') {
			if l.match('=') {
				kind = TokPipePipeEq
			} else {
				kind = TokPipePipe
			}
		} else if l.match('=') {
			kind = TokPipeAssign
		} else {
			kind = TokPipe
		}
	case '^':
		if l.match('=') {
			kind = TokCaretAssign
		} else {
			kind = TokCaret
		}
	}

	return Token{
		Kind:      kind,
		Span:      Span{Start: uint32(start), End: uint32(l.pos)},
		Raw:       l.src[start:l.pos],
		Value:     l.src[start:l.pos],
		LineBreak: lineBreak,
	}
}

func (l *Lexer) match(ch byte) bool {
	if l.pos < len(l.src) && l.src[l.pos] == ch {
		l.pos++
		return true
	}
	return false
}

func isIdentStartASCII(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_' || ch == '$'
}

func isIdentPartASCII(ch byte) bool {
	return isIdentStartASCII(ch) || (ch >= '0' && ch <= '9')
}

func isDecDigit(ch byte) bool { return ch >= '0' && ch <= '9' }
func isHexDigit(ch byte) bool {
	return (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')
}
func isOctDigit(ch byte) bool { return ch >= '0' && ch <= '7' }
func isBinDigit(ch byte) bool { return ch == '0' || ch == '1' }

// regexLineTermAt reports whether a line terminator starts at byte i of src:
// \n, \r, or U+2028 or U+2029, which a regex literal may not contain.
func regexLineTermAt(src string, i int) bool {
	r, _ := utf8.DecodeRuneInString(src[i:])
	return r == '\n' || r == '\r' || r == '\u2028' || r == '\u2029'
}
