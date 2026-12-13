// Package locale provides BCP-47 locale tag parsing, canonicalization, and
// deterministic locale-aware string comparison for IsoJS.
package locale

import (
	"errors"
	"slices"
	"strings"
)

// ErrInvalidTag is returned when a BCP-47 locale tag fails structural
// validation.
var ErrInvalidTag = errors.New("invalid BCP-47 locale tag")

// BCP-47 subtag length bounds.
const (
	minLanguageLen = 2
	maxLanguageLen = 3
	scriptLen      = 4
	regionAlphaLen = 2
	regionDigitLen = 3
	minVariantLen  = 4
	maxVariantLen  = 8
)

// Tag represents a canonicalized BCP-47 language tag.
type Tag struct {
	// Language is the language subtag.
	Language string
	// Script is the script subtag, or empty.
	Script string
	// Region is the region subtag, or empty.
	Region string
	// Variants lists the variant subtags.
	Variants []string
}

// Parse validates and canonicalizes a BCP-47 locale tag string.
func Parse(input string) (Tag, error) {
	// Normalize whitespace and reject empty tags early.
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return Tag{}, ErrInvalidTag
	}

	// Split subtags on '-' and validate the required primary language subtag.
	parts := strings.Split(trimmed, "-")
	lang := strings.ToLower(parts[0])
	if !isASCIIAlpha(lang) || len(lang) < minLanguageLen || len(lang) > maxLanguageLen {
		return Tag{}, ErrInvalidTag
	}

	// Start the tag from its language subtag and parse the remaining subtags from
	// the second.
	tag := Tag{Language: lang}
	idx := 1

	// Parse optional 4-letter title-cased script subtag.
	if idx < len(parts) && len(parts[idx]) == scriptLen && isASCIIAlpha(parts[idx]) {
		tag.Script = toTitleASCII(parts[idx])
		idx++
	}

	// Parse optional 2-letter or 3-digit region subtag.
	if idx < len(parts) && isValidRegion(parts[idx]) {
		tag.Region = strings.ToUpper(parts[idx])
		idx++
	}

	// Parse remaining variant subtags, sort them canonically and reject duplicates.
	for idx < len(parts) {
		v := strings.ToLower(parts[idx])
		if !isValidVariant(v) {
			return Tag{}, ErrInvalidTag
		}
		tag.Variants = append(tag.Variants, v)
		idx++
	}
	slices.Sort(tag.Variants)
	if len(slices.Compact(tag.Variants)) != len(tag.Variants) {
		return Tag{}, ErrInvalidTag
	}
	return tag, nil
}

// Canonicalize parses input and returns its canonical BCP-47 string form.
func Canonicalize(input string) (string, error) {
	tag, err := Parse(input)
	if err != nil {
		return "", err
	}
	return tag.String(), nil
}

// String formats the tag in canonical BCP-47 hyphen-separated form.
func (t Tag) String() string {
	// Assemble non-empty subtags in canonical BCP-47 order.
	parts := make([]string, 0, 3+len(t.Variants))
	if t.Language != "" {
		parts = append(parts, t.Language)
	}
	if t.Script != "" {
		parts = append(parts, t.Script)
	}
	if t.Region != "" {
		parts = append(parts, t.Region)
	}
	parts = append(parts, t.Variants...)
	return strings.Join(parts, "-")
}

// CompareStrings performs a deterministic, case-folded comparison of a and b,
// breaking case-folded ties by exact code-point order.
func CompareStrings(a, b string, _ Tag) int {
	// Compare case-folded strings first for predictable locale collation.
	la := strings.ToLower(a)
	lb := strings.ToLower(b)
	if cmp := strings.Compare(la, lb); cmp != 0 {
		return cmp
	}
	return strings.Compare(a, b)
}

func isASCIIAlpha(s string) bool {
	// Verify every byte is an ASCII letter.
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
			return false
		}
	}
	return true
}

func isASCIIDigit(s string) bool {
	// Verify every byte is an ASCII decimal digit.
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isASCIIAlnum(s string) bool {
	// Verify every byte is an ASCII letter or decimal digit.
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isLetter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		isDigit := c >= '0' && c <= '9'
		if !isLetter && !isDigit {
			return false
		}
	}
	return true
}

func isValidRegion(s string) bool {
	if len(s) == regionAlphaLen && isASCIIAlpha(s) {
		return true
	}
	return len(s) == regionDigitLen && isASCIIDigit(s)
}

func isValidVariant(s string) bool {
	// BCP-47 variants are 5-8 alnum characters or 4 characters starting with a digit.
	if !isASCIIAlnum(s) || len(s) < minVariantLen || len(s) > maxVariantLen {
		return false
	}
	if len(s) == minVariantLen {
		return s[0] >= '0' && s[0] <= '9'
	}
	return true
}

func toTitleASCII(s string) string {
	// Uppercase the first byte and lowercase the remainder.
	lower := strings.ToLower(s)
	b := []byte(lower)
	if len(b) > 0 && b[0] >= 'a' && b[0] <= 'z' {
		b[0] -= 'a' - 'A'
	}
	return string(b)
}
