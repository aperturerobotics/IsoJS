package vm

import (
	"math"
	"strings"
	"unicode"
)

// StrId is an alias of StrID kept for callers using the older spelling.
type StrId = StrID

// InvalidId is a sentinel Id representing no object (alias of NoID).
const InvalidId Id = NoID

// MaxArrayLen is the maximum JavaScript array length (2^32 - 1).
const MaxArrayLen = (1 << 32) - 1

// MaxStringLen is the upper bound on string length in bytes.
const MaxStringLen = 1 << 28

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

// BigVal returns a BigInt Value carrying b directly, without a heap object.
func BigVal(b BigNum) Value { return Value{Kind: KindBig, Big: &b} }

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
	IterKeys IterKind = iota
	IterValues
	IterEntries
)

// IsJSWhitespace reports whether r is a JavaScript whitespace or line terminator.
func IsJSWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', '\u00a0', '\u1680',
		'\u2028', '\u2029', '\u202f', '\u205f', '\u3000', '\ufeff':
		return true
	}
	if r >= '\u2000' && r <= '\u200a' {
		return true
	}
	// Any other Unicode space separator (category Zs) is WhiteSpace; unlike
	// unicode.IsSpace this excludes U+0085 NEXT LINE, which is not.
	return unicode.Is(unicode.Zs, r)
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

// QuoteString formats s as a single-quoted JS string literal for error messages.
func QuoteString(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('\'')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString("\\\\")
		case '\'':
			b.WriteString("\\'")
		case '\n':
			b.WriteString("\\n")
		case '\r':
			b.WriteString("\\r")
		case '\t':
			b.WriteString("\\t")
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('\'')
	return b.String()
}

// Value represents a dynamically typed JavaScript value.
type Value struct {
	Kind ValueKind
	Bool bool
	Num  float64
	Str  StrID
	Obj  Id
	Sym  uint32
	// Big carries a host-created BigInt (see BigVal); nil for BigInts the VM
	// interned on its heap, which are referenced by Obj instead.
	Big *BigNum
}
