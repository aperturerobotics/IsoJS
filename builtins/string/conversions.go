package strbuiltin

import (
	"strconv"

	"github.com/aperturerobotics/isojs/value"
)

// FastMath identifies native Math functions eligible for fast-path dispatch.
type FastMath uint8

// FastNone marks a native function with no fast-path implementation.
const FastNone FastMath = 0

// Fast-path tags of the native functions an interpreter may evaluate inline.
const (
	// FastGeneratorNext tags a generator's next method.
	FastGeneratorNext FastMath = iota + 1
	// FastStrCharCodeAt tags String.prototype.charCodeAt.
	FastStrCharCodeAt
	// FastFloor tags Math.floor.
	FastFloor
	// FastCeil tags Math.ceil.
	FastCeil
	// FastTrunc tags Math.trunc.
	FastTrunc
	// FastRound tags Math.round.
	FastRound
	// FastAbs tags Math.abs.
	FastAbs
	// FastSqrt tags Math.sqrt.
	FastSqrt
	// FastSin tags Math.sin.
	FastSin
	// FastCos tags Math.cos.
	FastCos
	// FastLog tags Math.log.
	FastLog
	// FastFround tags Math.fround.
	FastFround
	// FastMin tags Math.min.
	FastMin
	// FastMax tags Math.max.
	FastMax
	// FastImul tags Math.imul.
	FastImul
)

// RegExpData holds the compiled pattern, canonical source and flags, and lastIndex of a RegExp object.
type RegExpData struct {
	// Source is the canonical pattern source text.
	Source string
	// Flags is the canonical flag string.
	Flags string
	// Regex is the compiled pattern.
	Regex *Regex
	// LastIndex is the position a global or sticky match starts from.
	LastIndex float64
}

// LocaleProvider performs host-backed locale-sensitive comparison and formatting.
type LocaleProvider interface {
	// Compare orders a and b under the collation for tags, returning a negative, zero, or positive result.
	Compare(a, b string, tags []string) (int, error)
	// FormatNumber formats x for the locale tags.
	FormatNumber(x float64, tags []string) (string, error)
}

// itoa formats a non-negative array index as its canonical property key.
func itoa(i int) string { return strconv.Itoa(i) }

// NumberToString formats n as ECMAScript Number::toString with radix 10 does.
func NumberToString(n float64) string {
	return value.NumToString(n)
}

// StringToNumber converts s as ECMAScript StringToNumber does, returning NaN for invalid input.
func StringToNumber(s string) float64 {
	return value.StrToNum(s)
}

// digitValue returns the numeric value of an ASCII alphanumeric digit, or -1.
func digitValue(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'z':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'Z':
		return int(c-'A') + 10
	}
	return -1
}
