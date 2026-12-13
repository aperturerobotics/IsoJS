// Package strings implements the per-run string arena, property-key interner,
// and WTF-16 carrier encoding for strings containing unpaired UTF-16 surrogates.
package strings

import (
	"math"
	"strconv"
	stdstrings "strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Mark starts an escape sequence in carrier text. U+10FFFF is a noncharacter
// that rarely appears in ordinary text.
const Mark rune = '\U0010FFFF'

const (
	// markStr is the UTF-8 encoding of Mark, used for zero-allocation scans.
	markStr = "\U0010FFFF"
	// payloadBase encodes a lone surrogate u as payloadBase + (u - 0xD800).
	payloadBase uint32 = 0x10F000
	surrogateLo uint32 = 0xD800
	surrogateHi uint32 = 0xE000
	highSurrLo  uint16 = 0xD800
	highSurrHi  uint16 = 0xDC00
	lowSurrLo   uint16 = 0xDC00
	lowSurrHi   uint16 = 0xE000
)

// IsASCII reports whether s contains only ASCII bytes (< 0x80).
func IsASCII(s string) bool {
	// Fast byte scan for non-ASCII high bits.
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// HasMark reports whether s contains the carrier escape sentinel U+10FFFF.
func HasMark(s string) bool {
	return stdstrings.Contains(s, markStr)
}

// FromUnits encodes UTF-16 code units into canonical run text: plain UTF-8
// when well-formed and free of Mark, or carrier text otherwise.
func FromUnits(units []uint16) string {
	// Decode UTF-16 pairs and escape lone surrogates or literal Mark runes.
	var out stdstrings.Builder
	out.Grow(len(units))
	for i := 0; i < len(units); i++ {
		u := units[i]
		if u >= highSurrLo && u < highSurrHi {
			if i+1 < len(units) && units[i+1] >= lowSurrLo && units[i+1] < lowSurrHi {
				r := utf16.DecodeRune(rune(u), rune(units[i+1]))
				i++
				PushChar(&out, r)
				continue
			}
			// Lone high surrogate.
			out.WriteRune(Mark)
			out.WriteRune(rune(payloadBase + uint32(u) - surrogateLo))
			continue
		}
		if u >= lowSurrLo && u < lowSurrHi {
			// Lone low surrogate.
			out.WriteRune(Mark)
			out.WriteRune(rune(payloadBase + uint32(u) - surrogateLo))
			continue
		}
		out.WriteRune(rune(u))
	}
	return out.String()
}

// PushChar appends a decoded Unicode scalar value to carrier-safe run text,
// doubling Mark so real U+10FFFF characters remain distinguishable from escapes.
func PushChar(out *stdstrings.Builder, c rune) {
	out.WriteRune(c)
	if c == Mark {
		out.WriteRune(Mark)
	}
}

// UnitsOf decodes run text (plain UTF-8 or carrier) back into UTF-16 code units.
func UnitsOf(text string) []uint16 {
	// Scan runes and expand carrier escapes back into raw surrogate code units.
	out := make([]uint16, 0, len(text))
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		i += size
		if r == Mark && i < len(text) {
			next, nextSize := utf8.DecodeRuneInString(text[i:])
			if next == Mark {
				i += nextSize
			} else if uint32(next) >= payloadBase && uint32(next) < payloadBase+0x800 {
				i += nextSize
				out = append(out, uint16(surrogateLo+uint32(next)-payloadBase))
				continue
			}
		}
		if r >= 0x10000 {
			r1, r2 := utf16.EncodeRune(r)
			out = append(out, uint16(r1), uint16(r2))
		} else {
			out = append(out, uint16(r))
		}
	}
	return out
}

// CodePointAt returns the carrier slice for the single logical code point
// starting at byte offset at, including any two-rune carrier escape sequence.
func CodePointAt(text string, at int) (string, bool) {
	// Validate byte offset and decode one rune plus an optional carrier payload.
	if at < 0 || at >= len(text) {
		return "", false
	}
	rest := text[at:]
	r, end := utf8.DecodeRuneInString(rest)
	if r == Mark && end < len(rest) {
		next, nextSize := utf8.DecodeRuneInString(rest[end:])
		if next == Mark || (uint32(next) >= payloadBase && uint32(next) < payloadBase+0x800) {
			end += nextSize
		}
	}
	return rest[:end], true
}

// HostText converts internal run text to valid UTF-8 for external consumers,
// replacing any lone surrogates with U+FFFD.
func HostText(s string) string {
	// Fast path when no carrier sentinel is present.
	if !HasMark(s) {
		return s
	}
	var out stdstrings.Builder
	out.Grow(len(s))
	var pendingHigh uint16
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		if r == Mark && i < len(s) {
			next, nextSize := utf8.DecodeRuneInString(s[i:])
			if next == Mark {
				i += nextSize
				if pendingHigh != 0 {
					out.WriteRune(utf8.RuneError)
					pendingHigh = 0
				}
				out.WriteRune(Mark)
				continue
			}
			if uint32(next) >= payloadBase && uint32(next) < payloadBase+0x800 {
				i += nextSize
				u := uint16(surrogateLo + uint32(next) - payloadBase)
				if u >= highSurrLo && u < highSurrHi {
					if pendingHigh != 0 {
						out.WriteRune(utf8.RuneError)
					}
					pendingHigh = u
				} else if pendingHigh != 0 {
					out.WriteRune(utf16.DecodeRune(rune(pendingHigh), rune(u)))
					pendingHigh = 0
				} else {
					out.WriteRune(utf8.RuneError)
				}
				continue
			}
		}
		if pendingHigh != 0 {
			out.WriteRune(utf8.RuneError)
			pendingHigh = 0
		}
		out.WriteRune(r)
	}
	if pendingHigh != 0 {
		out.WriteRune(utf8.RuneError)
	}
	return out.String()
}

// ExternalText converts external UTF-8 into carrier-safe run text by doubling
// any literal Mark characters.
func ExternalText(s string) string {
	if !HasMark(s) {
		return s
	}
	return stdstrings.ReplaceAll(s, markStr, markStr+markStr)
}

// IndexOfKey parses a canonical JavaScript array index in [0, 2^32-2].
func IndexOfKey(s string) (uint32, bool) {
	// Reject empty strings, leading zeros (except "0"), and non-digits.
	if len(s) == 0 || len(s) > 10 {
		return 0, false
	}
	if len(s) > 1 && s[0] == '0' {
		return 0, false
	}
	var val uint64
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		val = val*10 + uint64(c-'0')
	}
	if val >= math.MaxUint32 {
		return 0, false
	}
	return uint32(val), true
}

// WriteNum appends the JavaScript string representation of n to out.
func WriteNum(out *stdstrings.Builder, n float64) {
	// Handle special IEEE-754 values first.
	switch {
	case math.IsNaN(n):
		out.WriteString("NaN")
		return
	case math.IsInf(n, 1):
		out.WriteString("Infinity")
		return
	case math.IsInf(n, -1):
		out.WriteString("-Infinity")
		return
	case n == 0:
		out.WriteByte('0')
		return
	}

	// Write integers and plain decimals with strconv.
	var buf [32]byte
	abs := math.Abs(n)
	if math.Trunc(n) == n && abs < 9007199254740992.0 {
		out.Write(strconv.AppendInt(buf[:0], int64(n), 10))
		return
	}
	if abs >= 1e-6 && abs < 1e21 {
		out.Write(strconv.AppendFloat(buf[:0], n, 'f', -1, 64))
		return
	}

	// Format in scientific notation and strip leading zeros from exponent (e.g. e+07 -> e+7).
	b := strconv.AppendFloat(buf[:0], n, 'e', -1, 64)
	for i := 0; i < len(b); i++ {
		if b[i] == 'e' && i+2 < len(b) {
			out.Write(b[:i+2])
			exp := b[i+2:]
			for len(exp) > 1 && exp[0] == '0' {
				exp = exp[1:]
			}
			out.Write(exp)
			return
		}
	}
	out.Write(b)
}
