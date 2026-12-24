package vm

import (
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// StrId is an alias of StrID kept for callers using the older spelling.
type StrId = StrID

// InvalidId is a sentinel Id representing no object (alias of NoID).
const InvalidId Id = NoID

// MaxArrayLen is the maximum JavaScript array length (2^32 - 1).
const MaxArrayLen = (1 << 32) - 1

// MaxStringLen is the upper bound, in UTF-8 bytes, on a string a built-in
// builds incrementally (join, JSON.stringify, byte decoding). It matches
// psychoscript's MAX_STRING_LEN, which also measures the UTF-8 length.
const MaxStringLen = 1 << 24

// MaxSafeInteger is 2^53 - 1.
const MaxSafeInteger = 9007199254740991.0

// UndefVal returns the undefined value.
func UndefVal() Value { return UndefValue() }

// UninitVal returns the uninitialized hole/TDZ sentinel value.
func UninitVal() Value { return UninitValue() }

// NullVal returns the null value.
func NullVal() Value { return NullValue() }

// BoolVal returns a boolean Value.
func BoolVal(b bool) Value { return BoolValue(b) }

// NumVal returns a numeric Value.
func NumVal(n float64) Value { return NumValue(n) }

// StrVal returns a string Value.
func StrVal(s StrId) Value { return StrValue(s) }

// ObjVal returns an object Value referencing heap object id.
func ObjVal(id Id) Value { return ObjValue(id) }

// IsUndef reports whether v is undefined.
func (v Value) IsUndef() bool { return v.Kind == KindUndef }

// IsUninit reports whether v is an uninitialized hole.
func (v Value) IsUninit() bool { return v.Kind == KindUninit }

// IsNull reports whether v is null.
func (v Value) IsNull() bool { return v.Kind == KindNull }

// IsNullish reports whether v is null, undefined, or uninitialized.
func (v Value) IsNullish() bool {
	return v.Kind == KindUndef || v.Kind == KindNull || v.Kind == KindUninit
}

// IterKind selects what an iterator yields for each element.
type IterKind uint8

const (
	// IterKeys is the iteration kind that yields keys.
	IterKeys IterKind = iota
	// IterValues is the iteration kind that yields values.
	IterValues
	// IterEntries is the iteration kind that yields key and value pairs.
	IterEntries
)

// IsJSWhitespace reports whether r is a JavaScript whitespace or line terminator.
func IsJSWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', '\u00a0', '\u1680',
		'\u2028', '\u2029', '\u202f', '\u205f', '\u3000', '\ufeff':
		return true
	}
	if r < 0x80 {
		return false
	}
	if r >= '\u2000' && r <= '\u200a' {
		return true
	}
	// Any other Unicode space separator (category Zs) is WhiteSpace; unlike
	// unicode.IsSpace this excludes U+0085 NEXT LINE, which is not.
	return unicode.Is(unicode.Zs, r)
}

// isASCIISpace reports whether c is one of the ASCII JS whitespace bytes:
// tab, line feed, vertical tab, form feed, carriage return or space.
func isASCIISpace(c byte) bool {
	return c == ' ' || (c >= '\t' && c <= '\r')
}

// TrimJSSpace removes leading and trailing JS WhiteSpace and LineTerminator
// code points, as strings.TrimFunc with IsJSWhitespace does. It skips ASCII
// whitespace bytes directly and decodes runes only from the first non ASCII
// byte at either edge.
func TrimJSSpace(s string) string {
	return TrimRightJSSpace(TrimLeftJSSpace(s))
}

// TrimLeftJSSpace removes leading JS WhiteSpace and LineTerminator code
// points, as strings.TrimLeftFunc with IsJSWhitespace does.
func TrimLeftJSSpace(s string) string {
	// Skip ASCII whitespace, handing a non ASCII edge to the rune scan.
	i := 0
	for i < len(s) && isASCIISpace(s[i]) {
		i++
	}
	if i < len(s) && s[i] >= utf8.RuneSelf {
		return strings.TrimLeftFunc(s[i:], IsJSWhitespace)
	}
	return s[i:]
}

// TrimRightJSSpace removes trailing JS WhiteSpace and LineTerminator code
// points, as strings.TrimRightFunc with IsJSWhitespace does.
func TrimRightJSSpace(s string) string {
	// Drop ASCII whitespace, handing a non ASCII edge to the rune scan.
	j := len(s)
	for j > 0 && isASCIISpace(s[j-1]) {
		j--
	}
	if j > 0 && s[j-1] >= utf8.RuneSelf {
		return strings.TrimRightFunc(s[:j], IsJSWhitespace)
	}
	return s[:j]
}

// ToInteger implements ECMAScript ToIntegerOrInfinity on a float64.
func ToInteger(n float64) float64 {
	// Map NaN and signed zero to +0, preserve infinities, and truncate finite values.
	if math.IsNaN(n) || n == 0 {
		return 0
	}
	if math.IsInf(n, 0) {
		return n
	}
	t := math.Trunc(n)
	if t == 0 {
		return 0
	}
	return t
}

// NumToString formats a float64 according to JavaScript Number::toString(10).
func NumToString(n float64) string {
	return formatJSNumber(n)
}

// QuoteString formats s as a double-quoted string literal for error
// messages, as psychoscript's convert::quote does: JSON's escapes, with
// other control characters and lone surrogates as lowercase \u escapes.
func QuoteString(s string) string {
	// Quote the text, escaping each rune. A string holding lone surrogates is walked by UTF-16 units instead.
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	if !HasMark(s) {
		for _, r := range s {
			quoteRune(&b, r)
		}
	} else {
		// A marked string holds lone surrogates; walk its UTF-16 units.
		units := UnitsOf(s)
		for i := 0; i < len(units); i++ {
			u := units[i]
			switch {
			case utf16.IsSurrogate(rune(u)) && u < 0xdc00 && i+1 < len(units) && units[i+1] >= 0xdc00 && units[i+1] < 0xe000:
				quoteRune(&b, utf16.DecodeRune(rune(u), rune(units[i+1])))
				i++
			case utf16.IsSurrogate(rune(u)):
				fmt.Fprintf(&b, "\\u%04x", u)
			default:
				quoteRune(&b, rune(u))
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// quoteRune writes r as QuoteString escapes it.
func quoteRune(b *strings.Builder, r rune) {
	switch r {
	case '"':
		b.WriteString(`\"`)
	case '\\':
		b.WriteString(`\\`)
	case '\n':
		b.WriteString(`\n`)
	case '\r':
		b.WriteString(`\r`)
	case '\t':
		b.WriteString(`\t`)
	case '\b':
		b.WriteString(`\b`)
	case '\f':
		b.WriteString(`\f`)
	default:
		if r < 0x20 {
			fmt.Fprintf(b, "\\u%04x", r)
			return
		}
		b.WriteRune(r)

		// The mark that carries lone surrogates stands for itself doubled.
		if r == LoneSurrogateMark {
			b.WriteRune(r)
		}
	}
}

// Value represents a dynamically typed JavaScript value.
type Value struct {
	// Kind is the value's kind, which selects the field that holds its payload.
	Kind ValueKind
	// Bool is the payload of a boolean.
	Bool bool
	// _ is an array of two so the Go register ABI passes every Value in
	// memory: spread over registers, a Value parameter copied whole was
	// spilled in narrow stores and read back in 16 byte loads, which cannot
	// forward and stalled each callback entry (array_sort_numbers 17 percent
	// slower).
	_ [2]byte
	// ref is the payload of a string, object, BigInt or symbol, read through
	// Str, Obj and Sym; Kind says which. Sharing one field keeps Value at 16
	// bytes, a power of two, so no Value in a slice straddles a cache line
	// and an index scales by a shift. At 24 bytes the benchmark cases ran 6
	// to 20 percent slower on thumper.
	ref uint32
	// Num is the payload of a number.
	Num float64
}

// Str returns a string's id; Kind must be KindStr.
func (v Value) Str() StrID { return StrID(v.ref) }

// Obj returns an object's or BigInt's id; Kind must be KindObj or KindBig.
func (v Value) Obj() Id { return Id(v.ref) }

// Sym returns a symbol's id; Kind must be KindSym.
func (v Value) Sym() uint32 { return v.ref }

// Value holds no pointer: a BigInt lives inline in Obj or as a heap object
// (see (*Vm).BigVal). Slices of Values are then never scanned by the Go
// collector and stores into them need no write barrier.
