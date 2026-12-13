package regexpsyntax

import (
	"testing"
	"unicode/utf16"
)

type stubUnicode struct{}

func (stubUnicode) Property(expr string, mode Mode) (bool, bool) {
	switch expr {
	case "ASCII", "Letter", "General_Category=Letter":
		return false, true
	case "RGI_Emoji":
		return true, mode == ModeUnicodeSets
	default:
		return false, false
	}
}

func (stubUnicode) Identifier(ch uint32, start bool) bool {
	return ch == 0x03B1 // Greek alpha
}

func toUTF16(s string) []uint16 {
	return utf16.Encode([]rune(s))
}

func expectOK(t *testing.T, pat string, mode Mode) {
	// Assert that pat passes syntax validation in mode.
	t.Helper()
	if code := Check(toUTF16(pat), mode, stubUnicode{}); code != CodeNone {
		t.Fatalf("expected OK for %q (mode %d), got %v (%s)", pat, mode, code, code.Message())
	}
}

func expectErr(t *testing.T, pat string, mode Mode, want Code) {
	// Assert that pat fails syntax validation in mode with error code want.
	t.Helper()
	code := Check(toUTF16(pat), mode, stubUnicode{})
	if code == CodeNone {
		t.Fatalf("expected error %v for %q (mode %d), got CodeNone", want, pat, mode)
	}
	if code != want {
		t.Fatalf("for %q (mode %d): got %v (%s), want %v (%s)", pat, mode, code, code.Message(), want, want.Message())
	}
}

func TestRegExpSyntaxBasicAndModes(t *testing.T) {
	// Quantifiers, lookbehinds, and assertions across Legacy and Unicode modes.
	expectOK(t, "(a|b)+?", ModeLegacy)
	expectOK(t, "(?=a)+", ModeLegacy)
	expectErr(t, "(?=a)+", ModeUnicode, CodeQuantifierWithoutAtom)
	expectErr(t, "(?<=a)+", ModeLegacy, CodeCantQuantifyAtom)
	expectErr(t, "\\b*", ModeLegacy, CodeQuantifierWithoutAtom)
	expectErr(t, "a{5,2}", ModeUnicode, CodeQuantifierOutOfOrder)
	expectErr(t, "a{1", ModeUnicode, CodeQuantifierIncomplete)

	// Unmatched brackets and parentheses across Legacy and Unicode modes.
	expectOK(t, "a{1", ModeLegacy)
	expectErr(t, "]", ModeUnicode, CodeBracketUnmatched)
	expectOK(t, "]", ModeLegacy)
	expectErr(t, "(abc", ModeLegacy, CodeMissingParentheses)
	expectErr(t, "abc)", ModeLegacy, CodeParenthesesUnmatched)
}

func TestRegExpSyntaxNamedGroupsAndModifiers(t *testing.T) {
	// Duplicate group names are allowed in separate alternatives, disallowed in same alternative.
	expectOK(t, "(?<x>a)|(?<x>b)", ModeUnicode)
	expectErr(t, "(?<x>a)(?<x>b)", ModeUnicode, CodeDuplicateGroupName)
	expectOK(t, "\\k<x>(?<x>a)", ModeUnicode)
	expectErr(t, "\\k<missing>(?<x>a)", ModeUnicode, CodeInvalidNamedBackReference)
	expectOK(t, "\\k<missing>", ModeLegacy)
	expectErr(t, "(?<1bad>a)", ModeUnicode, CodeInvalidGroupName)

	// Modifier groups (?ims-ims:...).
	expectOK(t, "(?i-m:abc)", ModeUnicode)
	expectErr(t, "(?ii:abc)", ModeUnicode, CodeInvalidRegularExpressionModifier)
	expectErr(t, "(?i-i:abc)", ModeUnicode, CodeInvalidRegularExpressionModifier)
	expectErr(t, "(?-:abc)", ModeUnicode, CodeInvalidRegularExpressionModifier)
}

func TestRegExpSyntaxCharacterClassesAndUnicodeSets(t *testing.T) {
	// Character class range order and class-in-range errors.
	expectOK(t, "[a-z]", ModeUnicode)
	expectErr(t, "[z-a]", ModeUnicode, CodeCharacterClassRangeOutOfOrder)
	expectErr(t, "[\\d-a]", ModeUnicode, CodeCharacterClassRangeInvalid)
	expectOK(t, "[\\d-a]", ModeLegacy)
	expectErr(t, "[abc", ModeLegacy, CodeCharacterClassUnmatched)

	// Unicode property escapes and v-mode class sets.
	expectOK(t, "\\p{ASCII}", ModeUnicode)
	expectErr(t, "\\p{UnknownProp}", ModeUnicode, CodeInvalidUnicodePropertyExpression)
	expectOK(t, "[\\p{ASCII}--[0-9]]", ModeUnicodeSets)
	expectOK(t, "[\\p{ASCII}&&\\p{Letter}]", ModeUnicodeSets)
	expectErr(t, "[a--b&&c]", ModeUnicodeSets, CodeInvalidClassSetOperation)
	expectOK(t, "[\\q{ab|c}]", ModeUnicodeSets)
	expectErr(t, "[^\\q{ab|c}]", ModeUnicodeSets, CodeNegatedClassSetMayContainStrings)

	// Negated string properties, forbidden syntax chars in \q, and unterminated \q.
	expectErr(t, "\\P{RGI_Emoji}", ModeUnicodeSets, CodeNegatedClassSetMayContainStrings)
	expectErr(t, "[\\q{ab]", ModeUnicodeSets, CodeInvalidClassSetCharacter)
	expectErr(t, "[\\q{ab", ModeUnicodeSets, CodeClassStringDisjunctionUnmatched)

	// Escapes in Unicode mode.
	expectErr(t, "\\a", ModeUnicode, CodeInvalidIdentityEscape)
	expectErr(t, "\\01", ModeUnicode, CodeInvalidOctalEscape)
	expectErr(t, "\\c1", ModeUnicode, CodeInvalidControlLetterEscape)
	expectErr(t, "\\u{110000}", ModeUnicode, CodeInvalidUnicodeCodePointEscape)
	expectErr(t, "\\u12", ModeUnicode, CodeInvalidUnicodeEscape)
	expectErr(t, "\\1", ModeUnicode, CodeInvalidBackreference)
	expectErr(t, "\\", ModeLegacy, CodeEscapeUnterminated)
}

func TestRegExpSyntaxMessagesAndEscapes(t *testing.T) {
	// Verify every defined Code has a non-empty Message, and CodeNone/out-of-range return empty.
	if CodeNone.Message() != "" || Code(250).Message() != "" {
		t.Fatal("expected empty message for CodeNone and out-of-range")
	}
	for c := CodePatternTooLarge; c <= CodeTooManyCaptures; c++ {
		if c.Message() == "" {
			t.Fatalf("Code(%d) has empty Message", c)
		}
	}

	// Legacy octal, hex, control, identity, and unicode surrogate-pair escapes.
	expectOK(t, "\\012\\377\\x41\\cA\\u0041\\uD83D\\uDE00", ModeLegacy)
	expectOK(t, "\\u{1F600}\\uD83D\\uDE00\\x7f\\cZ\\0", ModeUnicode)
	expectErr(t, "\\u{1F600", ModeUnicode, CodeInvalidUnicodeCodePointEscape)
	expectErr(t, "\\u{}", ModeUnicode, CodeInvalidUnicodeCodePointEscape)
	expectErr(t, "\\x1", ModeUnicode, CodeInvalidIdentityEscape)
	expectOK(t, "\\x1\\u12\\a\\c1\\8\\9", ModeLegacy)

	// Named groups with unicode escapes, non-ASCII identifiers, and nested alternations.
	expectOK(t, "(?<\\u0061\\u{62}>x)\\k<ab>", ModeUnicode)
	expectOK(t, "(?<\u03B1>x)\\k<\u03B1>", ModeUnicode)
	expectOK(t, "((?<x>a)|(?<x>b))(?<y>c)", ModeUnicode)
	expectErr(t, "(?<a-b>x)", ModeUnicode, CodeInvalidGroupName)
	expectErr(t, "(?<>x)", ModeUnicode, CodeInvalidGroupName)
	expectErr(t, "(?X:a)", ModeUnicode, CodeParenthesesTypeInvalid)
	expectOK(t, "(?:a)(?!b)(?<!c)(?<=d)", ModeUnicode)
}

func TestRegExpSyntaxClassSetsAndQuantifiers(t *testing.T) {
	// Nested class sets, double-punctuator errors, ranges, and builtin escapes in v-mode.
	expectOK(t, "[[a-z]&&[d-f]]", ModeUnicodeSets)
	expectOK(t, "[\\d\\D\\s\\S\\w\\W\\b\\-\\&]", ModeUnicodeSets)
	expectOK(t, "[[a-z]&&[^c-d]]", ModeUnicodeSets)
	expectOK(t, "[\\q{a|bc|}]", ModeUnicodeSets)

	// Invalid class-set operations.
	expectErr(t, "[a&&b--c]", ModeUnicodeSets, CodeInvalidClassSetOperation)
	expectErr(t, "[a--]", ModeUnicodeSets, CodeInvalidClassSetCharacter)
	expectErr(t, "[--a]", ModeUnicodeSets, CodeInvalidClassSetOperation)
	expectErr(t, "[&&a]", ModeUnicodeSets, CodeInvalidClassSetOperation)
	expectErr(t, "[a&&]", ModeUnicodeSets, CodeInvalidClassSetCharacter)

	// Forbidden class-set characters, range errors, and negated string properties.
	expectErr(t, "[(]", ModeUnicodeSets, CodeInvalidClassSetCharacter)
	expectErr(t, "[z-a]", ModeUnicodeSets, CodeCharacterClassRangeOutOfOrder)
	expectErr(t, "[\\d-z]", ModeUnicodeSets, CodeCharacterClassRangeInvalid)
	expectErr(t, "[\\p{RGI_Emoji}-a]", ModeUnicodeSets, CodeCharacterClassRangeInvalid)
	expectErr(t, "[^[\\p{RGI_Emoji}]]", ModeUnicodeSets, CodeNegatedClassSetMayContainStrings)
	expectOK(t, "[^[\\p{RGI_Emoji}&&\\p{ASCII}]]", ModeUnicodeSets)

	// Quantifier edge cases: exact count, open-ended, lazy, backreference, and oversized pattern.
	expectOK(t, "a{2}b{2,}c{2,5}?", ModeUnicode)
	expectErr(t, "a{2}*", ModeUnicode, CodeQuantifierWithoutAtom)
	expectErr(t, "*a", ModeLegacy, CodeQuantifierWithoutAtom)
	expectErr(t, "a}", ModeUnicode, CodeBracketUnmatched)
	expectOK(t, "a}", ModeLegacy)
	expectOK(t, "\\1(a)", ModeUnicode)
	if got := Check(make([]uint16, maxPatternLen+1), ModeLegacy, stubUnicode{}); got != CodePatternTooLarge {
		t.Fatalf("expected CodePatternTooLarge, got %v", got)
	}
}
