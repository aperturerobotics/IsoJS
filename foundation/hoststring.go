package foundation

import (
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	surrogateHighMin = 0xd800
	surrogateHighMax = 0xdbff
	surrogateLowMin  = 0xdc00
	surrogateLowMax  = 0xdfff
)

// HostString holds a JavaScript string, preserving unpaired UTF-16 surrogates
// without loss while keeping valid UTF-8 strings allocation-free.
type HostString struct {
	utf8  string
	units []uint16
	raw   bool
}

// NewHostString creates a HostString from a valid UTF-8 Go string.
func NewHostString(s string) HostString {
	return HostString{utf8: s}
}

// HostStringFromUTF16 creates a HostString from raw UTF-16 code units.
// If the units form valid Unicode without unpaired surrogates, it stores UTF-8 directly.
func HostStringFromUTF16(units []uint16) HostString {
	// Fast path: decode to UTF-8 directly when no unpaired surrogates are present.
	if !hasUnpairedSurrogate(units) {
		return HostString{utf8: string(utf16.Decode(units))}
	}

	// Preserve exact UTF-16 code units when unpaired surrogates exist.
	copied := slices.Clone(units)
	return HostString{units: copied, raw: true}
}

// AsUTF8 returns the string as UTF-8 and true if it contains no unpaired surrogates.
func (s HostString) AsUTF8() (string, bool) {
	if s.raw {
		return "", false
	}
	return s.utf8, true
}

// ToStringLossy returns the string as valid UTF-8, replacing any unpaired
// UTF-16 surrogate with U+FFFD.
func (s HostString) ToStringLossy() string {
	if !s.raw {
		return s.utf8
	}
	return string(utf16.Decode(s.units))
}

// UTF16 returns the UTF-16 code units of the string.
func (s HostString) UTF16() []uint16 {
	if s.raw {
		return slices.Clone(s.units)
	}
	return utf16.Encode([]rune(s.utf8))
}

// Equal reports whether s and other have identical UTF-16 code unit sequences.
func (s HostString) Equal(other HostString) bool {
	if !s.raw && !other.raw {
		return s.utf8 == other.utf8
	}
	if s.raw != other.raw {
		return false
	}
	return slices.Equal(s.units, other.units)
}

// EqualString reports whether s equals the given valid UTF-8 Go string.
func (s HostString) EqualString(other string) bool {
	if s.raw {
		return false
	}
	return s.utf8 == other
}

// String implements fmt.Stringer using lossy UTF-8 conversion.
func (s HostString) String() string {
	return s.ToStringLossy()
}

// hasUnpairedSurrogate reports whether units contains any unpaired UTF-16 surrogate.
func hasUnpairedSurrogate(units []uint16) bool {
	// Walk units checking that every high surrogate is paired with a following low surrogate.
	for i := 0; i < len(units); i++ {
		u := units[i]
		if u >= surrogateHighMin && u <= surrogateHighMax {
			if i+1 < len(units) && units[i+1] >= surrogateLowMin && units[i+1] <= surrogateLowMax {
				i++
				continue
			}
			return true
		}
		if u >= surrogateLowMin && u <= surrogateLowMax {
			return true
		}
	}
	return false
}

// writeJSONString appends s as a JSON-quoted string to b, escaping control
// characters and unpaired UTF-16 surrogates as lowercase \uXXXX sequences.
func writeJSONString(b *strings.Builder, s HostString) {
	// Fast path for well-formed UTF-8 strings.
	if !s.raw {
		writeJSONUTF8(b, s.utf8)
		return
	}

	// Decode UTF-16 code units one by one, escaping unpaired surrogates directly.
	b.WriteByte('"')
	for i := 0; i < len(s.units); i++ {
		u := s.units[i]
		if u >= surrogateHighMin && u <= surrogateHighMax {
			if i+1 < len(s.units) && s.units[i+1] >= surrogateLowMin && s.units[i+1] <= surrogateLowMax {
				r := utf16.DecodeRune(rune(u), rune(s.units[i+1]))
				writeJSONRune(b, r)
				i++
				continue
			}
			writeHexEscape(b, u)
			continue
		}
		if u >= surrogateLowMin && u <= surrogateLowMax {
			writeHexEscape(b, u)
			continue
		}
		writeJSONRune(b, rune(u))
	}
	b.WriteByte('"')
}

// writeJSONUTF8 appends a valid UTF-8 string as a JSON-quoted string to b.
func writeJSONUTF8(b *strings.Builder, s string) {
	// Write quotes and copy plain runs in bulk between escaped characters.
	b.WriteByte('"')
	start := 0
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			if c >= 0x20 && c != '"' && c != '\\' {
				i++
				continue
			}
			if start < i {
				b.WriteString(s[start:i])
			}
			writeJSONRune(b, rune(c))
			i++
			start = i
			continue
		}
		_, size := utf8.DecodeRuneInString(s[i:])
		i += size
	}
	if start < len(s) {
		b.WriteString(s[start:])
	}
	b.WriteByte('"')
}

// writeJSONRune appends a single Unicode scalar value using JSON string escaping.
func writeJSONRune(b *strings.Builder, r rune) {
	// Escape mandatory JSON characters and ASCII control characters.
	switch r {
	case '"':
		b.WriteString("\\\"")
	case '\\':
		b.WriteString("\\\\")
	case '\b':
		b.WriteString("\\b")
	case '\f':
		b.WriteString("\\f")
	case '\n':
		b.WriteString("\\n")
	case '\r':
		b.WriteString("\\r")
	case '\t':
		b.WriteString("\\t")
	default:
		if r < 0x20 {
			writeHexEscape(b, uint16(r))
		} else {
			b.WriteRune(r)
		}
	}
}

// writeHexEscape appends a lowercase \uXXXX escape for code unit u.
func writeHexEscape(b *strings.Builder, u uint16) {
	// Format four lowercase hex digits without fmt overhead.
	const hexDigits = "0123456789abcdef"
	buf := [6]byte{
		'\\', 'u',
		hexDigits[(u>>12)&0xf],
		hexDigits[(u>>8)&0xf],
		hexDigits[(u>>4)&0xf],
		hexDigits[u&0xf],
	}
	b.Write(buf[:])
}
