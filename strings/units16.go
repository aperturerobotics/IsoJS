package strings

import (
	"iter"
	"unicode/utf16"
	"unicode/utf8"
)

// Units16 iterates over the UTF-16 code units of a StrRef, reading either
// stored code units or encoding UTF-8 text on the fly.
type Units16 struct {
	units   []uint16 // stored code units of a carrier, or nil
	text    string   // remaining UTF-8 text when units is nil
	pending uint16   // low surrogate still to emit after an astral character
	hasPend bool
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
