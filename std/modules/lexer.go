package modules

import (
	"encoding/json"
	"strings"
)

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokIdent
	tokString
	tokNumber
	tokTemplate
	tokRegex
	tokPunct
)

const backtickByte = '\x60'

type token struct {
	kind  tokenKind
	start int
	end   int
	text  string
}

// lexModule tokenizes JavaScript/TypeScript source into non-whitespace, non-comment tokens
// with exact byte offsets into code.
func lexModule(code string) []token {
	return lexTokens(code, 0, nil)
}

// lexTokens tokenizes code[from:] with offsets into code, as lexModule(code[from:]) would after shifting. ends
// memoizes template literal ends by start offset (see scanTemplate); nil disables it.
func lexTokens(code string, from int, ends map[int]int) []token {
	// Scan code sequentially, tracking whether a '/' can start a regex literal.
	var tokens []token
	i := from
	n := len(code)
	for i < n {
		c := code[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\f' || c == '\v' {
			i++
			continue
		}
		if c == '/' && i+1 < n && code[i+1] == '/' {
			i += 2
			for i < n && code[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < n && code[i+1] == '*' {
			i += 2
			for i+1 < n && !(code[i] == '*' && code[i+1] == '/') {
				i++
			}
			if i+1 < n {
				i += 2
			} else {
				i = n
			}
			continue
		}
		if c == '\'' || c == '"' {
			start := i
			i = scanQuotedString(code, i, c)
			tokens = append(tokens, token{kind: tokString, start: start, end: i, text: code[start:i]})
			continue
		}
		if c == backtickByte {
			start := i
			i = scanTemplate(code, i, ends)
			tokens = append(tokens, token{kind: tokTemplate, start: start, end: i, text: code[start:i]})
			continue
		}
		if c == '/' && expectsRegex(tokens) {
			start := i
			i = scanRegexLiteral(code, i)
			tokens = append(tokens, token{kind: tokRegex, start: start, end: i, text: code[start:i]})
			continue
		}
		if isIdentStart(c) {
			start := i
			i++
			for i < n && isIdentPart(code[i]) {
				i++
			}
			tokens = append(tokens, token{kind: tokIdent, start: start, end: i, text: code[start:i]})
			continue
		}
		if c >= '0' && c <= '9' {
			start := i
			i = scanNumber(code, i)
			tokens = append(tokens, token{kind: tokNumber, start: start, end: i, text: code[start:i]})
			continue
		}
		start := i
		end := scanPunct(code, i)
		tokens = append(tokens, token{kind: tokPunct, start: start, end: end, text: code[start:end]})
		i = end
	}
	return tokens
}

func scanQuotedString(code string, start int, quote byte) int {
	i := start + 1
	for i < len(code) {
		if code[i] == '\\' {
			i += 2
			continue
		}
		if code[i] == quote {
			return i + 1
		}
		if code[i] == '\n' {
			return i
		}
		i++
	}
	return len(code)
}

// scanTemplateLiteral returns the end of the template literal at start, or len(code) when it never closes.
func scanTemplateLiteral(code string, start int) int {
	return scanTemplate(code, start, nil)
}

// scanTemplate is scanTemplateLiteral with ends memoizing the end of every closed template literal it scans, keyed by
// start offset. A closed literal's end does not depend on how far code extends past it, so a memoized end is reused
// whenever code still reaches it. This keeps validating nested templates linear: each level's substitutions are
// scanned and lexed again, but the templates nested in them are skipped in one step instead of rescanned.
func scanTemplate(code string, start int, ends map[int]int) int {
	// Reuse the end of a literal already scanned over this code.
	if end, ok := ends[start]; ok && end <= len(code) {
		return end
	}
	i := start + 1
	n := len(code)
	for i < n {
		if code[i] == '\\' {
			i += 2
			continue
		}
		if code[i] == backtickByte {
			if ends != nil {
				ends[start] = i + 1
			}
			return i + 1
		}
		if code[i] == '$' && i+1 < n && code[i+1] == '{' {
			i += 2
			depth := 1
			for i < n && depth > 0 {
				switch code[i] {
				case '\\':
					i += 2
					continue
				case '\'', '"':
					i = scanQuotedString(code, i, code[i])
					continue
				case backtickByte:
					i = scanTemplate(code, i, ends)
					continue
				case '{':
					depth++
				case '}':
					depth--
				}
				i++
			}
			continue
		}
		i++
	}
	return n
}

func scanRegexLiteral(code string, start int) int {
	// Scan from the byte after the opening slash to the closing slash, skipping
	// escapes and treating a slash inside a character class as text, then take the
	// flags after it.
	i := start + 1
	n := len(code)
	inClass := false
	for i < n {
		c := code[i]
		if c == '\\' {
			i += 2
			continue
		}
		if c == '[' {
			inClass = true
		} else if c == ']' {
			inClass = false
		} else if c == '/' && !inClass {
			i++
			for i < n && isIdentPart(code[i]) {
				i++
			}
			return i
		} else if c == '\n' {
			return i
		}
		i++
	}
	return n
}

func scanNumber(code string, start int) int {
	i := start
	n := len(code)
	for i < n && (isIdentPart(code[i]) || code[i] == '.') {
		i++
	}
	return i
}

func scanPunct(code string, start int) int {
	if start+2 < len(code) && code[start:start+3] == "..." {
		return start + 3
	}
	if start+1 < len(code) {
		two := code[start : start+2]
		switch two {
		case "=>", "==", "!=", "<=", ">=", "&&", "||", "??", "++", "--", "+=", "-=", "*=", "/=", "%=":
			return start + 2
		}
	}
	return start + 1
}

func expectsRegex(tokens []token) bool {
	// Treat a regex as possible at the start, after a keyword that takes an
	// operand, and after punctuation other than a closing bracket or an increment.
	if len(tokens) == 0 {
		return true
	}
	prev := tokens[len(tokens)-1]
	if prev.kind == tokIdent {
		switch prev.text {
		case "return", "throw", "case", "in", "of", "typeof", "void", "delete", "new", "await", "yield", "else":
			return true
		}
		return false
	}
	if prev.kind == tokPunct {
		switch prev.text {
		case ")", "]", "++", "--":
			return false
		default:
			return true
		}
	}
	return false
}

func isIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '$' || c >= 0x80
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}

// isASCIIIdentifier reports whether name can follow a dot in JavaScript property access.
func isASCIIIdentifier(name string) bool {
	if len(name) == 0 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '$'
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isAlpha {
			return false
		}
		if !isAlpha && !isDigit {
			return false
		}
	}
	return true
}

// PropertyAccess renders a JavaScript property access expression on moduleVar for exportName.
func PropertyAccess(moduleVar, exportName string) string {
	if isASCIIIdentifier(exportName) {
		return moduleVar + "." + exportName
	}
	return moduleVar + "[" + quoteJS(exportName) + "]"
}

func quoteJS(text string) string {
	raw, err := json.Marshal(text)
	if err != nil {
		return "\"\""
	}
	return string(raw)
}

func unquoteJS(raw string) string {
	// Return a short string as it is, and decode a double-quoted string with the
	// JSON decoder when it parses.
	if len(raw) < 2 {
		return raw
	}
	quote := raw[0]
	inner := raw[1 : len(raw)-1]
	if quote == '"' {
		var s string
		if err := json.Unmarshal([]byte(raw), &s); err == nil {
			return s
		}
	}

	// Handle single-quoted or non-standard JS string escapes.
	var b strings.Builder
	b.Grow(len(inner))
	for i := 0; i < len(inner); i++ {
		if inner[i] != '\\' || i+1 >= len(inner) {
			b.WriteByte(inner[i])
			continue
		}
		i++
		switch inner[i] {
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case '\\', '\'', '"':
			b.WriteByte(inner[i])
		default:
			b.WriteByte(inner[i])
		}
	}
	return b.String()
}

// PickPrefix selects a collision-free identifier prefix ("__ps_" or "__psN_") in a single O(N) pass.
func PickPrefix(code string) string {
	// Scan all occurrences of "__ps" to find whether "__ps_" or "__ps<N>_" already appear in code.
	bareUsed := false
	usedIndices := make(map[uint32]struct{})
	n := len(code)
	for i := 0; i+4 < n; {
		if code[i:i+4] == "__ps" {
			j := i + 4
			if code[j] == '_' {
				bareUsed = true
				i = j + 1
				continue
			}
			digitStart := j
			for j < n && code[j] >= '0' && code[j] <= '9' {
				j++
			}
			if j > digitStart && j < n && code[j] == '_' {
				var val uint64
				overflow := false
				for k := digitStart; k < j; k++ {
					val = val*10 + uint64(code[k]-'0')
					if val > 0xffffffff {
						overflow = true
						break
					}
				}
				if !overflow {
					usedIndices[uint32(val)] = struct{}{}
					i = j + 1
					continue
				}
			}
		}
		i++
	}
	if !bareUsed {
		return "__ps_"
	}
	for idx := uint32(1); ; idx++ {
		if _, used := usedIndices[idx]; !used {
			return "__ps" + u32ToString(idx) + "_"
		}
	}
}

func u32ToString(v uint32) string {
	// Write the decimal digits from the end of the buffer backwards.
	if v == 0 {
		return "0"
	}
	var buf [10]byte
	pos := len(buf)
	for v > 0 {
		pos--
		buf[pos] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[pos:])
}

func findOpenParen(text string) int {
	i := 0
	n := len(text)
	for i < n {
		switch text[i] {
		case '(':
			return i
		case '/':
			if i+1 < n && text[i+1] == '/' {
				i += 2
				for i < n && text[i] != '\n' {
					i++
				}
				continue
			}
			if i+1 < n && text[i+1] == '*' {
				i += 2
				for i+1 < n && !(text[i] == '*' && text[i+1] == '/') {
					i++
				}
				i += 2
				continue
			}
			i++
		default:
			i++
		}
	}
	return -1
}
