package compiler

import (
	"unicode"
	"unicode/utf8"
)

// method-text.go finds where a class method's source text starts, as the
// reference gives it to Function.prototype.toString (psychoscript
// compiler.rs skip_method_modifiers).

// methodTextStart returns the offset after a class element's leading
// modifiers: static and the TypeScript access, override, readonly,
// abstract and declare modifiers. It reads lowercase ASCII words from
// start, skipping the Unicode white space after each modifier, and stops
// at the first other word or character before keyAt; a comment ends the
// scan, so it stays in the text.
func methodTextStart(src string, start, keyAt uint32) uint32 {
	limit := min(int(keyAt), len(src))
	at := min(int(start), limit)
	for at < limit {
		// Skip white space, then read a lowercase word.
		at = skipSpace(src, at, limit)
		word := at
		for at < limit && src[at] >= 'a' && src[at] <= 'z' {
			at++
		}

		// Stop at a word that is no modifier or runs on into a name.
		if at == word || (at < len(src) && isNameByte(src[at])) {
			return uint32(word)
		}
		switch src[word:at] {
		case "static", "public", "private", "protected", "override", "readonly", "abstract", "declare":
		default:
			return uint32(word)
		}
		at = skipSpace(src, at, limit)
	}
	return uint32(at)
}

// skipSpace returns the offset of the first rune at or after at, before
// limit, that is no Unicode white space.
func skipSpace(src string, at, limit int) int {
	for at < limit {
		if b := src[at]; b < 0x80 {
			if b == ' ' || (b >= '\t' && b <= '\r') {
				at++
				continue
			}
			break
		}
		r, size := utf8.DecodeRuneInString(src[at:limit])
		if !unicode.IsSpace(r) {
			break
		}
		at += size
	}
	return at
}

// isNameByte reports an ASCII letter, digit, underscore or dollar sign.
func isNameByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_' || b == '$'
}
