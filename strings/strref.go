package strings

import (
	"iter"
	stdstrings "strings"
	"unicode/utf16"
	"unicode/utf8"
)

// StrRef is a borrowed view of a string with its ASCII flag and, for a
// carrier, its UTF-16 code units, for code-unit arithmetic as JavaScript does
// it. Units is nil for a string that is not a carrier.
type StrRef struct {
	S     string
	ASCII bool
	Units []uint16
}

// RefOf returns a view of run text that was not allocated in a Strings arena,
// decoding a carrier when needed.
func RefOf(text string) StrRef {
	r := StrRef{S: text, ASCII: IsASCII(text)}
	if HasMark(text) {
		r.Units = UnitsOf(text)
	}
	return r
}

// Len16 returns the length in UTF-16 code units, as JavaScript counts it.
func (r StrRef) Len16() int {
	switch {
	case r.Units != nil:
		return len(r.Units)
	case r.ASCII:
		return len(r.S)
	}
	// Count code units without allocating: astral characters take two.
	n := 0
	for _, c := range r.S {
		if c > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// UTF16 returns a fresh copy of the string's UTF-16 code units.
func (r StrRef) UTF16() []uint16 {
	if r.Units != nil {
		return append([]uint16(nil), r.Units...)
	}
	return utf16.Encode([]rune(r.S))
}

// Units16 iterates over the UTF-16 code units of a StrRef, reading either
// stored code units or encoding UTF-8 text on the fly.
type Units16 struct {
	units   []uint16 // stored code units of a carrier, or nil
	text    string   // remaining UTF-8 text when units is nil
	pending uint16   // low surrogate still to emit after an astral character
	hasPend bool
}

// Iter16 returns an iterator over the code units of r.
func (r StrRef) Iter16() *Units16 {
	if r.Units != nil {
		return &Units16{units: r.Units}
	}
	return &Units16{text: r.S}
}

// Next returns the next code unit and true, or 0 and false at the end.
func (it *Units16) Next() (uint16, bool) {
	// Stored code units are handed out one by one.
	if it.units != nil {
		if len(it.units) == 0 {
			return 0, false
		}
		u := it.units[0]
		it.units = it.units[1:]
		return u, true
	}

	// Text is decoded a character at a time, splitting astral ones in two.
	if it.hasPend {
		it.hasPend = false
		return it.pending, true
	}
	if it.text == "" {
		return 0, false
	}
	c, size := utf8.DecodeRuneInString(it.text)
	it.text = it.text[size:]
	if c <= 0xFFFF {
		return uint16(c), true
	}
	hi, lo := utf16.EncodeRune(c)
	it.pending, it.hasPend = uint16(lo), true
	return uint16(hi), true
}

// All returns the remaining code units as a range-over-func sequence.
func (it *Units16) All() iter.Seq[uint16] {
	return func(yield func(uint16) bool) {
		for u, ok := it.Next(); ok; u, ok = it.Next() {
			if !yield(u) {
				return
			}
		}
	}
}

// CodeUnit returns the code unit at index i, or false when out of range.
func (r StrRef) CodeUnit(i int) (uint16, bool) {
	switch {
	case i < 0:
		return 0, false
	case r.Units != nil:
		if i >= len(r.Units) {
			return 0, false
		}
		return r.Units[i], true
	case r.ASCII:
		if i >= len(r.S) {
			return 0, false
		}
		return uint16(r.S[i]), true
	}
	// Walk the text until code unit i.
	it := r.Iter16()
	for pos := 0; ; pos++ {
		u, ok := it.Next()
		if !ok || pos == i {
			return u, ok
		}
	}
}

// WellFormed reports whether the string is well-formed UTF-16: it holds no
// lone surrogate.
func (r StrRef) WellFormed() bool {
	units := r.Units
	for i := 0; i < len(units); i++ {
		switch u := units[i]; {
		case isHighSurrogate(u):
			if i+1 >= len(units) || !isLowSurrogate(units[i+1]) {
				return false
			}
			i++
		case isLowSurrogate(u):
			return false
		}
	}
	return true
}

// Slice16 returns the code units [start, end), clamped to the string, as run
// text. A slice that cuts a surrogate pair holds a lone surrogate.
func (r StrRef) Slice16(start, end int) string {
	if r.ASCII {
		s, e := clamp(start, len(r.S)), clamp(end, len(r.S))
		if s >= e {
			return ""
		}
		return r.S[s:e]
	}
	units := r.Units
	if units == nil {
		units = r.UTF16()
	}
	s, e := clamp(start, len(units)), clamp(end, len(units))
	if s >= e {
		return ""
	}
	return FromUnits(units[s:e])
}

// Cmp16 compares r and other by UTF-16 code units, as JavaScript orders
// strings, returning -1, 0 or +1.
func (r StrRef) Cmp16(other StrRef) int {
	if r.ASCII && other.ASCII {
		return stdstrings.Compare(r.S, other.S)
	}
	// Compare unit by unit; a proper prefix orders first.
	a, b := r.Iter16(), other.Iter16()
	for {
		ua, okA := a.Next()
		ub, okB := b.Next()
		switch {
		case !okA && !okB:
			return 0
		case !okA:
			return -1
		case !okB:
			return 1
		case ua != ub:
			if ua < ub {
				return -1
			}
			return 1
		}
	}
}

// clamp limits v to [0, n].
func clamp(v, n int) int { return max(0, min(v, n)) }

// isHighSurrogate reports whether u is a leading surrogate.
func isHighSurrogate(u uint16) bool { return u >= highSurrLo && u < highSurrHi }

// isLowSurrogate reports whether u is a trailing surrogate.
func isLowSurrogate(u uint16) bool { return u >= lowSurrLo && u < lowSurrHi }
