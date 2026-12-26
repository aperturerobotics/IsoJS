// Package ident says which characters spell a JavaScript identifier, for the
// lexers of the compiler and of the syntax tree.
package ident

import "unicode"

const (
	identASCIIStart uint8 = 1 << 0
	identASCIIPart  uint8 = 1 << 1
)

var asciiIdentTable = func() [128]uint8 {
	var tbl [128]uint8
	for c := byte('a'); c <= 'z'; c++ {
		tbl[c] = identASCIIStart | identASCIIPart
	}
	for c := byte('A'); c <= 'Z'; c++ {
		tbl[c] = identASCIIStart | identASCIIPart
	}
	for c := byte('0'); c <= '9'; c++ {
		tbl[c] = identASCIIPart
	}
	tbl['$'] = identASCIIStart | identASCIIPart
	tbl['_'] = identASCIIStart | identASCIIPart
	return tbl
}()

// Start reports whether r may begin an identifier: a character with the
// Unicode property ID_Start, $ or _.
func Start(r rune) bool {
	if uint32(r) < 0x80 {
		return asciiIdentTable[r]&identASCIIStart != 0
	}
	return unicode.In(r, unicode.L, unicode.Nl, unicode.Other_ID_Start) && !pattern(r)
}

// Part reports whether r may follow the first character of an identifier: a
// character with ID_Continue, $, or one of the two joiners.
func Part(r rune) bool {
	if uint32(r) < 0x80 {
		return asciiIdentTable[r]&identASCIIPart != 0
	}
	return Start(r) || r == '\u200C' || r == '\u200D' ||
		unicode.In(r, unicode.Mn, unicode.Mc, unicode.Nd, unicode.Pc, unicode.Other_ID_Continue) && !pattern(r)
}

// pattern reports whether r is reserved for syntax, which keeps a letter
// such as U+2E2F out of identifiers.
func pattern(r rune) bool {
	return unicode.In(r, unicode.Pattern_Syntax, unicode.Pattern_White_Space)
}
