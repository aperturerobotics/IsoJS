package compiler

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// unexpectedKeywords are the reserved words named as tokens (not identifiers) in an unexpected-token error.
var unexpectedKeywords = strings.Fields("break case catch class const continue debugger default delete do else " +
	"export extends false finally for function if import in instanceof new null return super switch this throw " +
	"true try typeof var void while with")

// unexpectedPunctuators lists punctuators longest first, so the first prefix match is the longest token.
var unexpectedPunctuators = []string{
	">>>=", "...", "===", "!==", "**=", "<<=", ">>=", ">>>", "&&=", "||=", "??=", "=>", "==",
	"!=", "<=", ">=", "&&", "||", "??", "?.", "++", "--", "+=", "-=", "*=", "/=", "%=", "&=",
	"|=", "^=", "**", "<<", ">>", "{", "}", "(", ")", "[", "]", ";", ",", "<", ">", "+", "-",
	"*", "/", "%", "&", "|", "^", "!", "~", "?", ":", "=", ".", "#",
}

// codeFrameWidth is the most UTF-16 units of one source line a code frame shows.
const codeFrameWidth = 120

// codeFrameEllipsis marks a code frame line cut short.
const codeFrameEllipsis = '…'

// nextTokenStart returns the offset of the first token at or after at,
// skipping white space, line terminators and comments.
func nextTokenStart(src string, at uint32) uint32 {
	i := int(at)
	for i < len(src) {
		r, size := utf8.DecodeRuneInString(src[i:])
		switch {
		case r == ' ' || r == '\t' || r == '\v' || r == '\f' || r == '\uFEFF' || isLineTerm(r) || unicode.Is(unicode.Zs, r):
			i += size
		case strings.HasPrefix(src[i:], "//"):
			for i < len(src) && src[i] != '\n' && src[i] != '\r' {
				i++
			}
		case strings.HasPrefix(src[i:], "/*"):
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				return uint32(len(src))
			}
			i += end + 4
		default:
			return uint32(i)
		}
	}
	return uint32(i)
}

// unexpectedToken names what the parser found unexpected at byte offset at the way V8 does, so a reader can tell
// which token a generic "Unexpected token" means: a string, template, number, keyword, identifier, or punctuator.
func unexpectedToken(src string, at uint32) string {
	// Classify the end of input and the single-character literal openers.
	if int(at) >= len(src) {
		return "Unexpected end of input"
	}
	rest := src[at:]
	c, size := utf8.DecodeRuneInString(rest)
	switch {
	case c == '"' || c == '\'':
		return "Unexpected string"
	case c == '`':
		return "Unexpected template string"
	case c == '@':
		return "Unexpected character '@'"
	case c >= '0' && c <= '9':
		return "Unexpected number"
	case c == '.' && len(rest) > 1 && rest[1] >= '0' && rest[1] <= '9':
		return "Unexpected number"
	}

	// Name a word as a keyword token or an identifier.
	if c == '$' || c == '_' || unicode.IsLetter(c) {
		end := size
		for end < len(rest) {
			r, n := utf8.DecodeRuneInString(rest[end:])
			if r != '$' && r != '_' && !unicode.IsLetter(r) && !unicode.IsNumber(r) {
				break
			}
			end += n
		}
		word := rest[:end]
		if slices.Contains(unexpectedKeywords, word) {
			return "Unexpected token '" + word + "'"
		}
		return "Unexpected identifier '" + word + "'"
	}

	// Name the longest punctuator starting here, or fall back to the generic reason.
	for _, p := range unexpectedPunctuators {
		if strings.HasPrefix(rest, p) {
			return "Unexpected token '" + p + "'"
		}
	}
	return "Unexpected token"
}

// CodeFrame returns the source around byte offset in code as Babel shows it: a blank line, the line before, the
// offset's line numbered and marked with ">", and a caret under its column. A line longer than 120 UTF-16 units shows
// the 120 around the column with ellipses, and the line before only when the window starts at the line's start.
// Tabs before the caret are kept so the caret lines up.
func CodeFrame(code string, offset uint32) string {
	// Locate the offset's 1-based line and 0-based UTF-16 column.
	ln, col := LineCol(code, offset)
	line, column := int(ln), int(col)-1
	lines := strings.Split(code, "\n")
	lineText := func(n int) []uint16 {
		return utf16.Encode([]rune(strings.TrimSuffix(lines[n-1], "\r")))
	}
	text := lineText(line)

	// Choose the window of a long line around the column, never splitting a surrogate pair.
	start, stop := 0, len(text)
	if len(text) > codeFrameWidth {
		start = min(max(column-codeFrameWidth/2, 0), len(text)-codeFrameWidth)
		stop = start + codeFrameWidth
		if text[start] >= 0xdc00 && text[start] <= 0xdfff {
			start++
		}
		if text[stop-1] >= 0xd800 && text[stop-1] < 0xdc00 {
			stop--
		}
	}

	// Build the shown line with ellipses where it was cut.
	shown := make([]uint16, 0, stop-start+2)
	if start > 0 {
		shown = append(shown, codeFrameEllipsis)
	}
	shown = append(shown, text[start:stop]...)
	if stop < len(text) {
		shown = append(shown, codeFrameEllipsis)
	}

	// Pad the caret under the column, keeping tabs so it lines up.
	caret := column - start
	if start > 0 {
		caret++
	}
	caret = min(max(caret, 0), len(shown))
	var padding strings.Builder
	for _, u := range shown[:caret] {
		if u == '\t' {
			padding.WriteByte('\t')
		} else {
			padding.WriteByte(' ')
		}
	}

	// Show the line before, cut to the frame width, when the window starts at the line's start.
	num := strconv.Itoa(line)
	gutter := func(n int) string {
		s := strconv.Itoa(n)
		return strings.Repeat(" ", len(num)-len(s)) + s
	}
	var out strings.Builder
	out.WriteString("\n\n")
	if line > 1 && start == 0 {
		prev := lineText(line - 1)
		if len(prev) > codeFrameWidth {
			cut := codeFrameWidth
			if prev[cut-1] >= 0xd800 && prev[cut-1] < 0xdc00 {
				cut--
			}
			prev = append(prev[:cut:cut], codeFrameEllipsis)
		}
		out.WriteString("  " + gutter(line-1) + " | " + string(utf16.Decode(prev)) + "\n")
	}
	out.WriteString("> " + num + " | " + string(utf16.Decode(shown)) + "\n")
	out.WriteString("  " + strings.Repeat(" ", len(num)) + " | " + padding.String() + "^")
	return out.String()
}

// LineCol returns the 1-based line and 1-based UTF-16 column of byte offset in code.
func LineCol(code string, offset uint32) (uint32, uint32) {
	// Count lines and UTF-16 units before the offset, clamped to the code.
	end := min(int(offset), len(code))
	before := code[:end]
	line := uint32(strings.Count(before, "\n")) + 1
	col := uint32(len(utf16.Encode([]rune(before[strings.LastIndexByte(before, '\n')+1:])))) + 1
	return line, col
}
