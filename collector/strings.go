package collector

import (
	"math"
)

// StrBuf represents one string slot managed by StringTable.
type StrBuf struct {
	// Text is the string text.
	Text string
	// Grow is the index of the grow buffer holding the text, or NoGrow.
	Grow uint32
	// WtfIdx is the index of the carrier code units in the Wtf table.
	WtfIdx uint32
	// HasWtf reports whether the string has carrier code units.
	HasWtf bool
}

// emptyStrBuf returns a cleared string slot with no shared buffer or WTF-16 side entry.
func emptyStrBuf() StrBuf {
	return StrBuf{Grow: NoGrow}
}

// parseArrayIndex returns the canonical array index (< math.MaxUint32) for text,
// or math.MaxUint32 if text is not a valid canonical array index.
func parseArrayIndex(text string) uint32 {
	// Refuse what no index can be: empty, longer than its ten digits, or
	// starting with a spare zero.
	if len(text) == 0 || len(text) > 10 || (len(text) > 1 && text[0] == '0') {
		return math.MaxUint32
	}

	// Read the digits, which cannot overflow n.
	var n uint64
	for i := range len(text) {
		c := text[i]
		if c < '0' || c > '9' {
			return math.MaxUint32
		}
		n = n*10 + uint64(c-'0')
	}
	if n >= math.MaxUint32 {
		return math.MaxUint32
	}
	return uint32(n)
}

// resizeSlice grows or truncates s to n elements, filling newly appended slots with fill.
func resizeSlice[T any](s []T, n int, fill T) []T {
	// Reslice when shrinking, otherwise grow into a new slice filled with fill.
	if n <= len(s) {
		return s[:n]
	}
	if cap(s) < n {
		next := make([]T, n)
		copy(next, s)
		for i := len(s); i < n; i++ {
			next[i] = fill
		}
		return next
	}
	oldLen := len(s)
	s = s[:n]
	for i := oldLen; i < n; i++ {
		s[i] = fill
	}
	return s
}
