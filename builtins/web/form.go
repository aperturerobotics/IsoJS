package web

import (
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	psstrings "github.com/aperturerobotics/isojs/strings"
)

const hexDigits = "0123456789ABCDEF"

func isFormUnreserved(b byte) bool {
	return (b >= '0' && b <= '9') ||
		(b >= 'A' && b <= 'Z') ||
		(b >= 'a' && b <= 'z') ||
		b == '*' || b == '-' || b == '.' || b == '_'
}

func appendFormEncoded(b *strings.Builder, s string) {
	// Percent-encode according to WHATWG application/x-www-form-urlencoded rules.
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == ' ':
			b.WriteByte('+')
		case isFormUnreserved(c):
			b.WriteByte(c)
		default:
			b.WriteByte('%')
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&0x0f])
		}
	}
}

func fromHex(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	default:
		return 0, false
	}
}

// decodeFormComponent decodes an application/x-www-form-urlencoded name or value: '+' becomes a
// space, valid %XX escapes are decoded, malformed '%' is kept, and invalid UTF-8 is replaced lossily.
func decodeFormComponent(s string) string {
	if !strings.ContainsAny(s, "+%") {
		return psstrings.LossyUTF8([]byte(s))
	}
	return psstrings.LossyUTF8(percentDecode(s, true))
}

// Serialize encodes a list of pairs using application/x-www-form-urlencoded format.
func Serialize(list []Pair) string {
	if len(list) == 0 {
		return ""
	}
	var b strings.Builder
	for i, p := range list {
		if i > 0 {
			b.WriteByte('&')
		}
		appendFormEncoded(&b, p.Name)
		b.WriteByte('=')
		appendFormEncoded(&b, p.Value)
	}
	return b.String()
}

// parseQuery decodes a query string (with optional leading '?') into pairs.
func parseQuery(s string) []Pair {
	// Drop a leading question mark, then decode each non-empty name=value segment.
	s = strings.TrimPrefix(s, "?")
	if s == "" {
		return nil
	}
	parts := strings.Split(s, "&")
	out := make([]Pair, 0, len(parts))
	for _, seg := range parts {
		if seg == "" {
			continue
		}
		name, val, _ := strings.Cut(seg, "=")
		out = append(out, Pair{
			Name:  decodeFormComponent(name),
			Value: decodeFormComponent(val),
		})
	}
	return out
}

// setPair replaces the first entry matching key and drops later duplicates in a single pass,
// or appends (key, val) if key is not present.
func setPair(list []Pair, key, val string) []Pair {
	// Replace the first entry with the key and drop its later duplicates, or add
	// the pair when the key was absent.
	found := false
	out := list[:0]
	for _, entry := range list {
		if entry.Name != key {
			out = append(out, entry)
			continue
		}
		if !found {
			out = append(out, Pair{Name: key, Value: val})
			found = true
		}
	}
	if !found {
		out = append(out, Pair{Name: key, Value: val})
	}
	return out
}

// utf16Cursor streams UTF-16 code units from a UTF-8 string without heap allocations.
type utf16Cursor struct {
	s   string
	pos int
	lo  uint16
	has bool
}

func (c *utf16Cursor) next() (uint16, bool) {
	// Return buffered low surrogate before decoding the next UTF-8 rune.
	if c.has {
		c.has = false
		return c.lo, true
	}
	if c.pos >= len(c.s) {
		return 0, false
	}

	// Return an ASCII byte as it is, and otherwise decode a rune and buffer the
	// low surrogate of one beyond the basic plane.
	if b := c.s[c.pos]; b < utf8.RuneSelf {
		c.pos++
		return uint16(b), true
	}
	r, size := utf8.DecodeRuneInString(c.s[c.pos:])
	c.pos += size
	if r <= 0xFFFF {
		return uint16(r), true
	}
	hi, lo := utf16.EncodeRune(r)
	c.lo = uint16(lo)
	c.has = true
	return uint16(hi), true
}

func compareUTF16(a, b string) int {
	// Fast path for identical strings.
	if a == b {
		return 0
	}
	ca, cb := utf16Cursor{s: a}, utf16Cursor{s: b}
	for {
		ua, oka := ca.next()
		ub, okb := cb.next()
		if !oka || !okb {
			switch {
			case oka:
				return 1
			case okb:
				return -1
			default:
				return 0
			}
		}
		if ua < ub {
			return -1
		}
		if ua > ub {
			return 1
		}
	}
}
