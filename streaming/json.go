package streaming

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// DecodeUTF8 decodes raw bytes as UTF-8 like Response.text(): each maximal
// invalid subsequence is replaced with one U+FFFD per the WHATWG encoding
// specification, and a leading BOM (U+FEFF) is stripped.
func DecodeUTF8(buf []byte) string {
	// Fast path for valid UTF-8: avoid per-rune decoding and builder overhead.
	if utf8.Valid(buf) {
		return string(bytes.TrimPrefix(buf, []byte{0xEF, 0xBB, 0xBF}))
	}
	var out strings.Builder
	out.Grow(len(buf))
	for i := 0; i < len(buf); {
		r, size := utf8.DecodeRune(buf[i:])
		if r != utf8.RuneError || size > 1 {
			out.Write(buf[i : i+size])
			i += size
			continue
		}
		out.WriteRune(utf8.RuneError)
		i += invalidPrefixLen(buf[i:])
	}
	return strings.TrimPrefix(out.String(), "\uFEFF")
}

// invalidPrefixLen returns the length of the maximal subpart of an ill-formed
// UTF-8 sequence at the start of b (Unicode Table 3-7): a lead byte followed by
// as many valid continuation bytes as it allows before the sequence breaks.
func invalidPrefixLen(b []byte) int {
	// Classify the lead byte of a UTF-8 sequence and the range its first
	// continuation byte must fall in.
	need, lo, hi := 0, byte(0x80), byte(0xBF)
	switch c := b[0]; {
	case c >= 0xC2 && c <= 0xDF:
		need = 1
	case c == 0xE0:
		need, lo = 2, 0xA0
	case c >= 0xE1 && c <= 0xEC, c == 0xEE, c == 0xEF:
		need = 2
	case c == 0xED:
		need, hi = 2, 0x9F
	case c == 0xF0:
		need, lo = 3, 0x90
	case c >= 0xF1 && c <= 0xF3:
		need = 3
	case c == 0xF4:
		need, hi = 3, 0x8F
	}
	n := 1
	for ; n <= need && n < len(b); n++ {
		if b[n] < lo || b[n] > hi {
			break
		}
		lo, hi = 0x80, 0xBF
	}
	return n
}

// JSONParseError returns the SyntaxError message for an invalid JSON string.
func JSONParseError(text string) string {
	res := ParseJSON(text)
	if res.IsErr() && res.Err.Kind == KindError && res.Err.Err != nil {
		return res.Err.Err.Message
	}
	return "JSON Parse error: Unable to parse JSON string"
}

// ParseJSON parses text as JSON, returning HostValue or a SyntaxError matching
// the host runtime's JSON.parse error messages.
func ParseJSON(text string) HostResult {
	// Lex the root token, parse one JSON value, and require EOF afterward.
	p := jsonParser{text: text}
	fail := func(msg string) HostResult {
		return ErrResult(ErrorValue(NamedError("SyntaxError", "JSON Parse error: "+msg)))
	}
	tok, errMsg := p.lex()
	if errMsg != "" {
		return fail(errMsg)
	}
	val, errMsg := p.value(tok)
	if errMsg != "" {
		return fail(errMsg)
	}

	// Reject any trailing tokens after the root value.
	next, errMsg := p.lex()
	if errMsg != "" || next.kind != tokEOF {
		return fail("Unable to parse JSON string")
	}
	return OkResult(val)
}

type tokKind uint8

const (
	tokEOF tokKind = iota
	tokPunct
	tokStr
	tokNum
	tokLit
	tokIdent
)

type jsonTok struct {
	kind  tokKind
	punct byte
	str   string
	num   float64
	lit   HostValue
}

type jsonParser struct {
	text string
	i    int
}

func (p *jsonParser) lex() (jsonTok, string) {
	// Skip JSON ASCII whitespace (space, tab, LF, CR).
	for p.i < len(p.text) {
		switch p.text[p.i] {
		case ' ', '\t', '\n', '\r':
			p.i++
			continue
		}
		break
	}
	if p.i >= len(p.text) {
		return jsonTok{kind: tokEOF}, ""
	}

	// Dispatch on the next byte.
	c := p.text[p.i]
	switch {
	case isJSONPunct(c):
		p.i++
		return jsonTok{kind: tokPunct, punct: c}, ""
	case c == '"':
		s, errMsg := p.parseString()
		if errMsg != "" {
			return jsonTok{}, errMsg
		}
		return jsonTok{kind: tokStr, str: s}, ""
	case c == '\'':
		return jsonTok{}, "Single quotes (') are not allowed in JSON"
	case c == '-' || (c >= '0' && c <= '9'):
		n, errMsg := p.parseNumber()
		if errMsg != "" {
			return jsonTok{}, errMsg
		}
		return jsonTok{kind: tokNum, num: n}, ""
	case isIdentStart(c):
		return p.parseWord(), ""
	default:
		r, _ := utf8.DecodeRuneInString(p.text[p.i:])
		return jsonTok{}, fmt.Sprintf("Unrecognized token '%c'", r)
	}
}

func (p *jsonParser) parseWord() jsonTok {
	// Match true/false/null prefixes first, then fall back to an identifier token.
	rest := p.text[p.i:]
	switch {
	case strings.HasPrefix(rest, "true"):
		p.i += 4
		return jsonTok{kind: tokLit, lit: BoolValue(true)}
	case strings.HasPrefix(rest, "false"):
		p.i += 5
		return jsonTok{kind: tokLit, lit: BoolValue(false)}
	case strings.HasPrefix(rest, "null"):
		p.i += 4
		return jsonTok{kind: tokLit, lit: NullValue()}
	}

	// Scan the identifier and return it as a word token.
	end := 0
	for end < len(rest) && isIdentContinue(rest[end]) {
		end++
	}
	p.i += end
	return jsonTok{kind: tokIdent, str: rest[:end]}
}

func (p *jsonParser) parseString() (string, string) {
	// Advance past opening quote and accumulate UTF-16 code units so surrogate
	// pairs from \uXXXX escapes decode identically to JS strings.
	p.i++
	var units []uint16
	for {
		if p.i >= len(p.text) {
			return "", "Unterminated string"
		}
		c := p.text[p.i]
		if c == '"' {
			p.i++
			return string(utf16.Decode(units)), ""
		}
		if c <= 0x1f {
			return "", "Unterminated string"
		}
		if c == '\\' {
			u, errMsg := p.parseEscape()
			if errMsg != "" {
				return "", errMsg
			}
			units = append(units, u)
			continue
		}
		r, size := utf8.DecodeRuneInString(p.text[p.i:])
		p.i += size
		units = utf16.AppendRune(units, r)
	}
}

func (p *jsonParser) parseEscape() (uint16, string) {
	// Require at least one byte after the backslash.
	if p.i+1 >= len(p.text) {
		return 0, "Unterminated string"
	}
	esc := p.text[p.i+1]
	p.i += 2

	// Handle single-character escapes.
	switch esc {
	case '"':
		return '"', ""
	case '\\':
		return '\\', ""
	case '/':
		return '/', ""
	case 'b':
		return '\b', ""
	case 'f':
		return '\f', ""
	case 'n':
		return '\n', ""
	case 'r':
		return '\r', ""
	case 't':
		return '\t', ""
	case 'u':
		return p.parseUnicodeEscape()
	default:
		r, _ := utf8.DecodeRuneInString(p.text[p.i-1:])
		return 0, fmt.Sprintf("Invalid escape character %c", r)
	}
}

func (p *jsonParser) parseUnicodeEscape() (uint16, string) {
	// Parse exactly 4 ASCII hexadecimal digits.
	const badUnicode = "\\u must be followed by 4 hex digits"
	if p.i+4 > len(p.text) {
		return 0, badUnicode
	}
	var v uint16
	for k := 0; k < 4; k++ {
		d, ok := hexDigit(p.text[p.i+k])
		if !ok {
			return 0, badUnicode
		}
		v = v<<4 | uint16(d)
	}
	p.i += 4
	return v, ""
}

func (p *jsonParser) parseNumber() (float64, string) {
	// Scan optional minus sign and integer part.
	start := p.i
	if p.text[p.i] == '-' {
		p.i++
	}
	if p.i >= len(p.text) {
		return 0, "Invalid number"
	}
	switch {
	case p.text[p.i] == '0':
		p.i++
	case p.text[p.i] >= '1' && p.text[p.i] <= '9':
		p.consumeDigits()
	default:
		return 0, "Invalid number"
	}

	// Scan optional fractional part.
	if p.i < len(p.text) && p.text[p.i] == '.' {
		p.i++
		if p.consumeDigits() == 0 {
			return 0, "Invalid digits after decimal point"
		}
	}

	// Scan optional exponent when followed by digits.
	if p.i < len(p.text) && (p.text[p.i] == 'e' || p.text[p.i] == 'E') {
		at := p.i + 1
		if at < len(p.text) && (p.text[at] == '+' || p.text[at] == '-') {
			at++
		}
		if at < len(p.text) && p.text[at] >= '0' && p.text[at] <= '9' {
			p.i = at
			p.consumeDigits()
		}
	}

	// The scan above only admits well-formed JSON numbers, so ParseFloat's sole
	// possible error is ErrRange, for which it already returns ±Inf (overflow)
	// or ±0 (underflow) per IEEE 754.
	n, _ := strconv.ParseFloat(p.text[start:p.i], 64)
	return n, ""
}

func (p *jsonParser) consumeDigits() int {
	from := p.i
	for p.i < len(p.text) && p.text[p.i] >= '0' && p.text[p.i] <= '9' {
		p.i++
	}
	return p.i - from
}

func (p *jsonParser) value(tok jsonTok) (HostValue, string) {
	switch tok.kind {
	case tokEOF:
		return UndefinedValue(), "Unexpected EOF"
	case tokStr:
		return StringValue(tok.str), ""
	case tokNum:
		return NumberValue(tok.num), ""
	case tokLit:
		return tok.lit, ""
	case tokIdent:
		return UndefinedValue(), fmt.Sprintf("Unexpected identifier \"%s\"", tok.str)
	}
	// The remaining token kind is punctuation.
	switch tok.punct {
	case '[':
		return p.parseArray()
	case '{':
		return p.parseObject()
	default:
		return UndefinedValue(), fmt.Sprintf("Unexpected token '%c'", tok.punct)
	}
}

func (p *jsonParser) parseArray() (HostValue, string) {
	// Handle empty array [] fast path.
	tok, errMsg := p.lex()
	if errMsg != "" {
		return UndefinedValue(), errMsg
	}
	if tok.kind == tokPunct && tok.punct == ']' {
		return ArrayValue(nil), ""
	}

	// Parse comma-separated elements until closing bracket.
	var items []HostValue
	for {
		val, errMsg := p.value(tok)
		if errMsg != "" {
			return UndefinedValue(), errMsg
		}
		items = append(items, val)
		sep, errMsg := p.lex()
		if errMsg != "" {
			return UndefinedValue(), errMsg
		}
		if sep.kind == tokPunct && sep.punct == ']' {
			return ArrayValue(items), ""
		}
		if sep.kind != tokPunct || sep.punct != ',' {
			return UndefinedValue(), "Expected ']'"
		}
		tok, errMsg = p.lex()
		if errMsg != "" {
			return UndefinedValue(), errMsg
		}
		if tok.kind == tokPunct && tok.punct == ']' {
			return UndefinedValue(), "Unexpected comma at the end of array expression"
		}
	}
}

func (p *jsonParser) parseObject() (HostValue, string) {
	// Parse first key or closing brace for an empty object.
	tok, errMsg := p.lex()
	if errMsg != "" {
		return UndefinedValue(), errMsg
	}
	if tok.kind == tokPunct && tok.punct == '}' {
		return ObjectValue(), ""
	}
	if tok.kind != tokStr {
		return UndefinedValue(), "Expected '}'"
	}

	// Parse key:value pairs using an index map so duplicate keys overwrite in O(1).
	var fields []ObjectField
	keyIndex := make(map[string]int)
	key := tok.str
	for {
		colon, errMsg := p.lex()
		if errMsg != "" {
			return UndefinedValue(), errMsg
		}
		if colon.kind != tokPunct || colon.punct != ':' {
			return UndefinedValue(), "Expected ':' before value in object property definition"
		}
		valTok, errMsg := p.lex()
		if errMsg != "" {
			return UndefinedValue(), errMsg
		}
		val, errMsg := p.value(valTok)
		if errMsg != "" {
			return UndefinedValue(), errMsg
		}
		if idx, exists := keyIndex[key]; exists {
			fields[idx].Value = val
		} else {
			keyIndex[key] = len(fields)
			fields = append(fields, ObjectField{Key: key, Value: val})
		}

		// Advance to next comma-separated property or closing brace.
		sep, errMsg := p.lex()
		if errMsg != "" {
			return UndefinedValue(), errMsg
		}
		if sep.kind == tokPunct && sep.punct == '}' {
			return ObjectValue(fields...), ""
		}
		if sep.kind != tokPunct || sep.punct != ',' {
			return UndefinedValue(), "Expected '}'"
		}
		nextKey, errMsg := p.lex()
		if errMsg != "" {
			return UndefinedValue(), errMsg
		}
		if nextKey.kind != tokStr {
			return UndefinedValue(), "Property name must be a string literal"
		}
		key = nextKey.str
	}
}

func isJSONPunct(c byte) bool {
	switch c {
	case '{', '}', '[', ']', ',', ':', '.', '(', ')', '=', ';':
		return true
	}
	return false
}

func isIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '$'
}

func isIdentContinue(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}

func hexDigit(c byte) (byte, bool) {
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
