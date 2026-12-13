// Package regex is the ECMAScript regular expression engine. The compiler
// uses it to reject an invalid literal while parsing, and the RegExp
// built-ins to match.
package regex

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// flagOrder lists the RegExp flags in their canonical order.
const flagOrder = "dgimsuvy"

// Indices of flags in flagOrder.
const (
	flagIndexIgnoreCase = 2
	flagIndexMultiline  = 3
	flagIndexDotAll     = 4
	flagIndexUnicode    = 5
	flagIndexSets       = 6
	flagIndexSticky     = 7
)

// ErrInvalidFlags reports flags that are unknown, repeated, or combine u
// with v.
var ErrInvalidFlags = errors.New("Invalid flags supplied to RegExp constructor.")

// Compile validates flags, returning them in canonical order, and compiles
// pattern, a WTF-8 string. It fails with ErrInvalidFlags or the pattern's
// syntax error.
func Compile(pattern, flags string) (*Regex, string, error) {
	// Reject unknown and repeated flags, and the combination of u with v.
	var seen [len(flagOrder)]bool
	for i := 0; i < len(flags); i++ {
		idx := strings.IndexByte(flagOrder, flags[i])
		if idx < 0 || seen[idx] {
			return nil, "", ErrInvalidFlags
		}
		seen[idx] = true
	}
	if seen[flagIndexUnicode] && seen[flagIndexSets] {
		return nil, "", ErrInvalidFlags
	}

	// Spell the accepted flags in canonical order.
	var canonical strings.Builder
	for i := range seen {
		if seen[i] {
			canonical.WriteByte(flagOrder[i])
		}
	}

	// Compile the pattern with the parsed flags.
	re, err := compileEngine(pattern, seen[flagIndexIgnoreCase], seen[flagIndexMultiline], seen[flagIndexDotAll],
		seen[flagIndexUnicode] || seen[flagIndexSets], seen[flagIndexSticky])
	if err != nil {
		return nil, "", err
	}
	return re, canonical.String(), nil
}

// Unanchored returns a copy of re that matches anywhere, as if without the
// sticky flag.
func (re *Regex) Unanchored() *Regex {
	cp := *re
	cp.sticky = false
	return &cp
}

// WTF-8 spells a lone surrogate as a three byte sequence led by 0xED with a
// second byte of at least 0xA0, which UTF-8 decoding rejects.
const (
	wtf8SurrogateLead   = 0xED
	wtf8SurrogateSecond = 0xA0
	surrogateMin        = 0xD800
)

// decodeWTF8 decodes the first code point of s, including a lone surrogate,
// and returns it with its size in bytes.
func decodeWTF8(s string) (rune, int) {
	if len(s) >= 3 && s[0] == wtf8SurrogateLead && s[1] >= wtf8SurrogateSecond &&
		s[1]&0xC0 == 0x80 && s[2]&0xC0 == 0x80 {
		return surrogateMin | rune(s[1]&0x1F)<<6 | rune(s[2]&0x3F), 3
	}
	return utf8.DecodeRuneInString(s)
}
