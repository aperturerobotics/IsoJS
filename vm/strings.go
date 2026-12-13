package vm

import (
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// LoneSurrogateMark is the U+10FFFF sentinel prefix used to encode lone UTF-16
// surrogates inside valid UTF-8 strings. A literal U+10FFFF is doubled.
const LoneSurrogateMark = '\U0010FFFF'

// HasMark reports whether s contains the lone-surrogate sentinel U+10FFFF.
func HasMark(s string) bool {
	return strings.ContainsRune(s, LoneSurrogateMark)
}

// UnitsOf decodes a string that may contain U+10FFFF lone-surrogate markers
// into its UTF-16 code unit sequence.
func UnitsOf(s string) []uint16 {
	var out []uint16
	// Walk UTF-8 runes, expanding marked lone surrogates and doubled marks.
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		if r == LoneSurrogateMark && i < len(s) {
			next, nsize := utf8.DecodeRuneInString(s[i:])
			if next == LoneSurrogateMark {
				i += nsize
				out = utf16.AppendRune(out, LoneSurrogateMark)
				continue
			}
			if next >= 0xE000 && next <= 0xE7FF {
				i += nsize
				out = append(out, uint16(0xD800+(next-0xE000)))
				continue
			}
		}
		out = utf16.AppendRune(out, r)
	}
	return out
}

// EncodeLoneSurrogate encodes a lone UTF-16 surrogate code unit (0xD800..0xDFFF)
// into the internal UTF-8 mark representation.
func EncodeLoneSurrogate(unit uint16) string {
	return string([]rune{LoneSurrogateMark, rune(0xE000 + (unit - 0xD800))})
}

// DecodeUTF16Strict converts UTF-16 code units to a valid UTF-8 string, returning
// false if any lone surrogate is present.
func DecodeUTF16Strict(units []uint16) (string, bool) {
	// Preallocate builder and validate surrogate pairs strictly.
	var b strings.Builder
	b.Grow(len(units))

	// Validate surrogate pairs and reject any unpaired high or low surrogate.
	for i := 0; i < len(units); i++ {
		u := units[i]
		if u >= 0xD800 && u <= 0xDBFF {
			if i+1 >= len(units) {
				return "", false
			}
			lo := units[i+1]
			if lo < 0xDC00 || lo > 0xDFFF {
				return "", false
			}
			b.WriteRune(utf16.DecodeRune(rune(u), rune(lo)))
			i++
		} else if u >= 0xDC00 && u <= 0xDFFF {
			return "", false
		} else {
			b.WriteRune(rune(u))
		}
	}
	return b.String(), true
}
