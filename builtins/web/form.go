package web

import (
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	psstrings "github.com/aperturerobotics/isojs/strings"
)

const hexDigits = "0123456789ABCDEF"

var formUnreservedTable = func() [256]bool {
	var tbl [256]bool
	for c := byte('0'); c <= '9'; c++ {
		tbl[c] = true
	}
	for c := byte('A'); c <= 'Z'; c++ {
		tbl[c] = true
	}
	for c := byte('a'); c <= 'z'; c++ {
		tbl[c] = true
	}
	tbl['*'] = true
	tbl['-'] = true
	tbl['.'] = true
	tbl['_'] = true
	return tbl
}()

var hexValTable = func() [256]byte {
	var tbl [256]byte
	for i := range tbl {
		tbl[i] = 0xFF
	}
	for c := byte('0'); c <= '9'; c++ {
		tbl[c] = c - '0'
	}
	for c := byte('a'); c <= 'f'; c++ {
		tbl[c] = c - 'a' + 10
	}
	for c := byte('A'); c <= 'F'; c++ {
		tbl[c] = c - 'A' + 10
	}
	return tbl
}()

func appendFormEncoded(b *strings.Builder, s string) {
	// Percent-encode according to WHATWG application/x-www-form-urlencoded rules.
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if formUnreservedTable[c] {
			continue
		}
		if i > start {
			b.WriteString(s[start:i])
		}
		if c == ' ' {
			b.WriteByte('+')
		} else {
			var esc [3]byte
			esc[0] = '%'
			esc[1] = hexDigits[c>>4]
			esc[2] = hexDigits[c&0x0f]
			b.Write(esc[:])
		}
		start = i + 1
	}
	if start < len(s) {
		b.WriteString(s[start:])
	}
}

func fromHex(c byte) (byte, bool) {
	v := hexValTable[c]
	return v, v < 16
}

// decodeFormComponent decodes an application/x-www-form-urlencoded name or value: '+' becomes a
// space, valid %XX escapes are decoded, malformed '%' is kept, and invalid UTF-8 is replaced lossily.
func decodeFormComponent(s string) string {
	ascii := true
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '+' || c == '%' {
			return psstrings.LossyUTF8(percentDecode(s, true))
		}
		if c >= utf8.RuneSelf {
			ascii = false
		}
	}
	if ascii || utf8.ValidString(s) {
		return s
	}
	return psstrings.LossyUTF8([]byte(s))
}

// Serialize encodes a list of pairs using application/x-www-form-urlencoded format.
func Serialize(list []Pair) string {
	if len(list) == 0 {
		return ""
	}
	need := len(list)*2 - 1
	for i := range list {
		need += len(list[i].Name) + len(list[i].Value)
	}
	var b strings.Builder
	b.Grow(need)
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
	out := make([]Pair, 0, strings.Count(s, "&")+1)
	for len(s) > 0 {
		var seg string
		seg, s, _ = strings.Cut(s, "&")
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
