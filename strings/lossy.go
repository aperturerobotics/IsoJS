package strings

import (
	"strings"
	"unicode/utf8"
)

// LossyUTF8 decodes data, replacing each maximal invalid subpart with
// U+FFFD, as Rust's String::from_utf8_lossy does.
func LossyUTF8(data []byte) string {
	if utf8.Valid(data) {
		return string(data)
	}
	var b strings.Builder
	b.Grow(len(data) + 2)
	start := 0
	for i := 0; i < len(data); {
		if data[i] < utf8.RuneSelf {
			i++
			continue
		}
		r, size := utf8.DecodeRune(data[i:])
		if r != utf8.RuneError || size > 1 {
			i += size
			continue
		}
		if i > start {
			b.Write(data[start:i])
		}
		b.WriteString("\xEF\xBF\xBD")
		i += invalidSubpartLen(data[i:])
		start = i
	}
	if start < len(data) {
		b.Write(data[start:])
	}
	return b.String()
}

// invalidSubpartLen is the length of the maximal subpart of the invalid
// sequence at the start of s: its lead byte and the continuation bytes that
// could still begin a valid sequence.
func invalidSubpartLen(s []byte) int {
	// The lead byte fixes how many continuation bytes may follow and the range of the first.
	lo, hi := byte(0x80), byte(0xBF)
	need := 0
	switch c := s[0]; {
	case c >= 0xC2 && c <= 0xDF:
		need = 1
	case c == 0xE0:
		need, lo = 2, 0xA0
	case c == 0xED:
		need, hi = 2, 0x9F
	case c >= 0xE1 && c <= 0xEF:
		need = 2
	case c == 0xF0:
		need, lo = 3, 0x90
	case c >= 0xF1 && c <= 0xF3:
		need = 3
	case c == 0xF4:
		need, hi = 3, 0x8F
	default:
		return 1
	}
	n := 1
	for n <= need && n < len(s) && s[n] >= lo && s[n] <= hi {
		n++
		lo, hi = 0x80, 0xBF
	}
	return n
}
