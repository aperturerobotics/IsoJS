package convert

import (
	stdstrings "strings"
	"unicode/utf16"

	pstr "github.com/aperturerobotics/isojs/strings"
	rt "github.com/aperturerobotics/isojs/vmrt"
)

const (
	maxRevisits      uint32 = 2048
	allowMapMinCount        = 8
	hexDigits               = "0123456789abcdef"
)

type textBuf interface {
	// Write appends raw bytes.
	Write([]byte) (int, error)
	// WriteByte appends one byte.
	WriteByte(byte) error
	// WriteString appends a string.
	WriteString(string) (int, error)
	// WriteRune appends one rune.
	WriteRune(rune) (int, error)
}

// Stringify configures JSON.stringify indentation, replacer callback, and
// property allow-list.
type Stringify struct {
	// Indent is the per level indentation text.
	Indent string
	// ReplacerFn is the replacer function, or nil when none was given.
	ReplacerFn *rt.Value
	// Allow lists the property names the output is restricted to.
	Allow []pstr.Atom
}

// Quote appends a JSON-quoted string to out, escaping control characters and
// any unpaired UTF-16 surrogates encoded in carrier text.
func Quote(out *stdstrings.Builder, s string) {
	if pstr.HasMark(s) {
		quoteUnits(out, s)
		return
	}
	quotePlain(out, s)
}

func writeHexEscape(out textBuf, u uint16) {
	// Format a 16-bit code unit as a lowercase \uXXXX JSON escape.
	var buf [6]byte
	buf[0] = '\\'
	buf[1] = 'u'
	buf[2] = hexDigits[(u>>12)&0xF]
	buf[3] = hexDigits[(u>>8)&0xF]
	buf[4] = hexDigits[(u>>4)&0xF]
	buf[5] = hexDigits[u&0xF]
	out.Write(buf[:])
}

func pushCharTo(out textBuf, c rune) {
	out.WriteRune(c)
	if c == pstr.Mark {
		out.WriteRune(pstr.Mark)
	}
}

func quotePlain(out textBuf, s string) {
	// Batch-copy unescaped spans and escape quotes, backslashes, and control bytes.
	out.WriteByte('"')
	start := 0
	for i := 0; i < len(s); i++ {
		b := s[i]
		var esc string
		switch b {
		case '"':
			esc = "\\\""
		case '\\':
			esc = "\\\\"
		case '\n':
			esc = "\\n"
		case '\r':
			esc = "\\r"
		case '\t':
			esc = "\\t"
		case 0x08:
			esc = "\\b"
		case 0x0c:
			esc = "\\f"
		default:
			if b >= 0x20 {
				continue
			}
		}
		out.WriteString(s[start:i])
		if esc != "" {
			out.WriteString(esc)
		} else {
			writeHexEscape(out, uint16(b))
		}
		start = i + 1
	}
	out.WriteString(s[start:])
	out.WriteByte('"')
}

func quoteUnits(out textBuf, s string) {
	// Decode carrier UTF-16 units so unpaired surrogates emit \uXXXX escapes.
	out.WriteByte('"')
	units := pstr.UnitsOf(s)
	for i := 0; i < len(units); i++ {
		u := units[i]
		if u >= 0xD800 && u < 0xDC00 {
			if i+1 < len(units) && units[i+1] >= 0xDC00 && units[i+1] < 0xE000 {
				r := utf16.DecodeRune(rune(u), rune(units[i+1]))
				i++
				pushCharTo(out, r)
				continue
			}
			writeHexEscape(out, u)
			continue
		}
		if u >= 0xDC00 && u < 0xE000 {
			writeHexEscape(out, u)
			continue
		}
		switch u {
		case '"':
			out.WriteString("\\\"")
		case '\\':
			out.WriteString("\\\\")
		case '\n':
			out.WriteString("\\n")
		case '\r':
			out.WriteString("\\r")
		case '\t':
			out.WriteString("\\t")
		case 0x08:
			out.WriteString("\\b")
		case 0x0c:
			out.WriteString("\\f")
		default:
			if u < 0x20 {
				writeHexEscape(out, u)
			} else {
				pushCharTo(out, rune(u))
			}
		}
	}
	out.WriteByte('"')
}
