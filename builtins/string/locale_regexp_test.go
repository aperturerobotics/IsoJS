package strbuiltin

import (
	"testing"
)

func TestIsValidLanguageTag(t *testing.T) {
	valid := []string{
		"en", "EN-us", "es-419", "zh-Hant", "zh-Hant-TW", "sr-Latn-RS", "de-DE-1996", "sl-rozaj", "en-1234",
		"en-u-co-phonebk", "en-u-ca-gregory-nu-latn", "en-a-bc-u-kn", "en-x-private", "en-x-a", "en-US-x-a-b",
		"en-Latn-US-valencia-u-ca-gregory-x-abc", "abcdefgh", "abc", "en-u-co-x-12345678",
	}
	for _, tag := range valid {
		if !isValidLanguageTag(tag) {
			t.Errorf("isValidLanguageTag(%q) = false", tag)
		}
	}
	invalid := []string{
		"", "e", "abcd", "abcdefghi", "en_US", "123", "e1", "en-", "en--US", "en-US-", "en-12", "en-1", "en-ab1",
		"en-abc", "en-12a", "en-u", "en-u-a", "en-u-co-u-kn", "en-U-co-u-kn", "en-x", "en-x-", "en-x-abcdefghi",
		"en-x-a_b", "en-abcdefghi", "en-ü", "en-Latn$", "x-private", "en-a-b",
	}
	for _, tag := range invalid {
		if isValidLanguageTag(tag) {
			t.Errorf("isValidLanguageTag(%q) = true", tag)
		}
	}
	for _, c := range []struct {
		s                    string
		alpha, digits, alnum bool
	}{
		{"", false, false, false}, {"az", true, false, true}, {"AZ", true, false, true}, {"09", false, true, true},
		{"a1", false, false, true}, {"a-", false, false, false}, {"@", false, false, false}, {"[", false, false, false},
		{"/", false, false, false}, {":", false, false, false}, {"`", false, false, false}, {"{", false, false, false},
	} {
		if got := isASCIIAlpha(c.s); got != c.alpha {
			t.Errorf("isASCIIAlpha(%q) = %v", c.s, got)
		}
		if got := isASCIIDigits(c.s); got != c.digits {
			t.Errorf("isASCIIDigits(%q) = %v", c.s, got)
		}
		if got := isASCIIAlnum(c.s); got != c.alnum {
			t.Errorf("isASCIIAlnum(%q) = %v", c.s, got)
		}
	}
	for _, c := range []struct {
		s  string
		ok bool
	}{{"phonebk", true}, {"abc-defgh123", true}, {"", false}, {"ab", false}, {"abcdefghi", false}, {"abc-", false},
		{"ab_c", false}} {
		if got := isWellFormedCollation(c.s); got != c.ok {
			t.Errorf("isWellFormedCollation(%q) = %v", c.s, got)
		}
	}
}

func TestQuoteString(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", `""`},
		{"plain é 😀", `"plain é 😀"`},
		{`say "hi"`, `"say \"hi\""`},
		{`a\b`, `"a\\b"`},
		{"l1\nl2\r\tx", `"l1\nl2\r\tx"`},
		{wtf(0xD800), `"\ud800"`},
		{"a" + wtf(0xDFFF) + "b", `"a\udfffb"`},
		{wtf(0xDBFF, 0x61), `"\udbffa"`},
		{"\x00\v\b\f", `"\u0000\u000b\b\f"`},
	}
	for _, c := range cases {
		if got := quoteString(c.in); got != c.want {
			t.Errorf("quoteString(%q) = %s, want %s", c.in, got, c.want)
		}
	}
}
