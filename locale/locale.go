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

func toLowerASCII(s string) string {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 'A' && c <= 'Z' {
			var stack [16]byte
			var buf []byte
			if len(s) <= len(stack) {
				buf = stack[:len(s)]
			} else {
				buf = make([]byte, len(s))
			}
			copy(buf, s[:i])
			for j := i; j < len(s); j++ {
				d := s[j]
				if d >= 'A' && d <= 'Z' {
					d += 'a' - 'A'
				}
				buf[j] = d
			}
			return string(buf)
		}
	}
	return s
}

func toUpperASCII(s string) string {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 'a' && c <= 'z' {
			var stack [16]byte
			var buf []byte
			if len(s) <= len(stack) {
				buf = stack[:len(s)]
			} else {
				buf = make([]byte, len(s))
			}
			copy(buf, s[:i])
			for j := i; j < len(s); j++ {
				d := s[j]
				if d >= 'a' && d <= 'z' {
					d -= 'a' - 'A'
				}
				buf[j] = d
			}
			return string(buf)
		}
	}
	return s
}

// Parse validates and canonicalizes a BCP-47 locale tag string.
func Parse(input string) (Tag, error) {
	// Normalize whitespace and reject empty tags early.
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return Tag{}, ErrInvalidTag
	}

	// Read subtags with strings.Cut to avoid allocating a slice.
	first, rest, more := strings.Cut(trimmed, "-")
	if len(first) < minLanguageLen || len(first) > maxLanguageLen || !isASCIIAlpha(first) {
		return Tag{}, ErrInvalidTag
	}
	tag := Tag{Language: toLowerASCII(first)}
	if !more {
		return tag, nil
	}

	sub, next, hasNext := strings.Cut(rest, "-")
	// Parse optional 4-letter title-cased script subtag.
	if len(sub) == scriptLen && isASCIIAlpha(sub) {
		tag.Script = toTitleASCII(sub)
		if !hasNext {
			return tag, nil
		}
		sub, next, hasNext = strings.Cut(next, "-")
	}

	// Parse optional 2-letter or 3-digit region subtag.
	if isValidRegion(sub) {
		tag.Region = toUpperASCII(sub)
		if !hasNext {
			return tag, nil
		}
		sub, next, hasNext = strings.Cut(next, "-")
	}

	// Parse remaining variant subtags, sort them canonically and reject duplicates.
	for {
		v := toLowerASCII(sub)
		if !isValidVariant(v) {
			return Tag{}, ErrInvalidTag
		}
		tag.Variants = append(tag.Variants, v)
		if !hasNext {
			break
		}
		sub, next, hasNext = strings.Cut(next, "-")
	}
	if len(tag.Variants) > 1 {
		slices.Sort(tag.Variants)
		if len(slices.Compact(tag.Variants)) != len(tag.Variants) {
			return Tag{}, ErrInvalidTag
		}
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
	if t.Script == "" && t.Region == "" && len(t.Variants) == 0 {
		return t.Language
	}
	var stack [32]byte
	buf := stack[:0]
	appendSub := func(sub string) {
		if sub == "" {
			return
		}
		if len(buf) > 0 {
			buf = append(buf, '-')
		}
		buf = append(buf, sub...)
	}
	appendSub(t.Language)
	appendSub(t.Script)
	appendSub(t.Region)
	for _, v := range t.Variants {
		appendSub(v)
	}
	return string(buf)
}

// CompareStrings performs a deterministic, case-folded comparison of a and b,
// breaking case-folded ties by exact code-point order.
func CompareStrings(a, b string, _ Tag) int {
	// Fast path ASCII strings in one allocation-free pass.
	n := min(len(a), len(b))
	exactDiff := 0
	for i := 0; i < n; i++ {
		ca, cb := a[i], b[i]
		if ca >= 0x80 || cb >= 0x80 {
			la := strings.ToLower(a)
			lb := strings.ToLower(b)
			if cmp := strings.Compare(la, lb); cmp != 0 {
				return cmp
			}
			return strings.Compare(a, b)
		}
		if exactDiff == 0 && ca != cb {
			if ca < cb {
				exactDiff = -1
			} else {
				exactDiff = 1
			}
		}
		la, lb := ca, cb
		if la >= 'A' && la <= 'Z' {
			la += 'a' - 'A'
		}
		if lb >= 'A' && lb <= 'Z' {
			lb += 'a' - 'A'
		}
		if la != lb {
			if la < lb {
				return -1
			}
			return 1
		}
	}
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	return exactDiff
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
