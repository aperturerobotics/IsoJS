// Package ident says which characters spell a JavaScript identifier, for the
// lexers of the compiler and of the syntax tree.
package ident

import "unicode"

// Start reports whether r may begin an identifier: a character with the
// Unicode property ID_Start, $ or _.
func Start(r rune) bool {
	if r < 0x80 {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '$' || r == '_'
	}
	return unicode.In(r, unicode.L, unicode.Nl, unicode.Other_ID_Start) && !pattern(r)
}

// Part reports whether r may follow the first character of an identifier: a
// character with ID_Continue, $, or one of the two joiners.
func Part(r rune) bool {
	if r < 0x80 {
		return Start(r) || r >= '0' && r <= '9'
	}
	return Start(r) || r == '\u200C' || r == '\u200D' ||
		unicode.In(r, unicode.Mn, unicode.Mc, unicode.Nd, unicode.Pc, unicode.Other_ID_Continue) && !pattern(r)
}

// pattern reports whether r is reserved for syntax, which keeps a letter
// such as U+2E2F out of identifiers.
func pattern(r rune) bool {
	return unicode.In(r, unicode.Pattern_Syntax, unicode.Pattern_White_Space)
}
