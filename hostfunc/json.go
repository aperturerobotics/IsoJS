package hostfunc

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// JSONParseError returns the SyntaxError message for an invalid JSON string.
func JSONParseError(text string) string {
	res := ParseJSON(text)
	if res.IsErr() && res.Thrown.Kind == HostKindError && res.Thrown.ErrVal != nil {
		return res.Thrown.ErrVal.Message.ToStringLossy()
	}
	return "JSON Parse error: Unable to parse JSON string"
}

// ParseJSON parses text as JSON, returning HostValue or a SyntaxError matching
// the host runtime's JSON.parse error messages.
func ParseJSON(text string) HostResult {
	// Lex the root token, parse one JSON value, and require EOF afterward.
	p := jsonParser{text: text}
	fail := func(msg string) HostResult {
		return ErrResult(ErrorValue(NamedHostError("SyntaxError", "JSON Parse error: "+msg)))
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
	text  HostString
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
		text, errMsg := p.parseString()
		if errMsg != "" {
			return jsonTok{}, errMsg
		}
		return jsonTok{kind: tokStr, text: text}, ""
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

func (p *jsonParser) parseString() (HostString, string) {
	// Step past the opening quote. Text without an escape, a control byte or
	// a byte past ASCII is copied as it is, apart from the document so that
	// it does not keep it.
	p.i++
	rest := p.text[p.i:]
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		if c == '"' {
			p.i += i + 1
			return NewHostString(strings.Clone(rest[:i])), ""
		}
		if c <= 0x1f || c == '\\' || c >= utf8.RuneSelf {
			break
		}
	}

	// Accumulate any other text as UTF-16 code units, keeping a lone surrogate
	// from a \uXXXX escape as the reference does.
	var units []uint16
	for {
		if p.i >= len(p.text) {
			return HostString{}, "Unterminated string"
		}
		c := p.text[p.i]
		if c == '"' {
			p.i++
			return HostStringFromUTF16(units), ""
		}
		if c <= 0x1f {
			return HostString{}, "Unterminated string"
		}
		if c == '\\' {
			u, errMsg := p.parseEscape()
			if errMsg != "" {
				return HostString{}, errMsg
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
		return HostValue{Kind: HostKindString, StrVal: tok.text}, ""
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
		return HostValue{Kind: HostArray, ArrayVal: []*HostValue{}}, ""
	}

	// Parse comma-separated elements until closing bracket.
	items := []*HostValue{}
	for {
		val, errMsg := p.value(tok)
		if errMsg != "" {
			return UndefinedValue(), errMsg
		}
		items = append(items, &val)
		sep, errMsg := p.lex()
		if errMsg != "" {
			return UndefinedValue(), errMsg
		}
		if sep.kind == tokPunct && sep.punct == ']' {
			return HostValue{Kind: HostArray, ArrayVal: items}, ""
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
	var fields []HostProperty
	keyIndex := make(map[jsonKey]int)
	key := tok.text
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
		k := jsonKey{key.utf8, unitsKey(key.utf16)}
		if idx, exists := keyIndex[k]; exists {
			fields[idx].Value = val
		} else {
			keyIndex[k] = len(fields)
			fields = append(fields, HostProperty{Key: key, Value: val})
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
		key = nextKey.text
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

// jsonKey is an object key in a map: its text, or the unitsKey of a key that
// holds a lone surrogate, whose text is empty.
type jsonKey struct{ text, units string }

// unitsKey is a map key for a string's UTF-16 code units, telling apart keys
// that differ only in a lone surrogate.
func unitsKey(units []uint16) string {
	b := make([]byte, 2*len(units))
	for i, u := range units {
		b[2*i], b[2*i+1] = byte(u>>8), byte(u)
	}
	return string(b)
}
