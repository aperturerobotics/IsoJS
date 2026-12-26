package strings

import (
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
		if u < utf8.RuneSelf {
			out.WriteByte(byte(u))
			continue
		}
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
	// Fast path pure ASCII strings without UTF-8 rune decoding.
	ascii := true
	for i := 0; i < len(text); i++ {
		if text[i] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	if ascii {
		out := make([]uint16, len(text))
		for i := 0; i < len(text); i++ {
			out[i] = uint16(text[i])
		}
		return out
	}
	// Scan runes and expand carrier escapes back into raw surrogate code units.
	out := make([]uint16, 0, len(text))
	for i := 0; i < len(text); {
		if c := text[i]; c < utf8.RuneSelf {
			out = append(out, uint16(c))
			i++
			continue
		}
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
