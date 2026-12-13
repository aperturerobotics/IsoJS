// Package rt provides the core value representation, object heap,
// ordered collections, and virtual machine state shared by built-in modules.
package rt

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode"
)

// Id identifies an allocated object on the VM heap.
type Id uint32

// Atom identifies an interned property key or symbol name.
type Atom uint32

// StrId identifies an interned string in the VM string table.
type StrId uint32

// MaxArrayLen is the upper bound on array and typed-array lengths enforced by built-ins.
const MaxArrayLen = 1 << 24

// MaxStringLen is the upper bound on UTF-16 code units in a built-in string result.
const MaxStringLen = 1 << 24

// Well-known symbol identifiers.
const (
	SymIterator      uint32 = 1
	SymAsyncIterator uint32 = 2
	SymToStringTag   uint32 = 3
)

// ValueKind discriminates JavaScript values stored in a Value.
type ValueKind uint8

const (
	KindUndef ValueKind = iota
	KindUninit
	KindNull
	KindBool
	KindNum
	KindStr
	KindSym
	KindBig
	KindObj
)

// BigNum represents an arbitrary-precision integer value (BigInt).
type BigNum struct {
	Value *big.Int
}

// NewBigNum constructs a BigNum from an int64.
func NewBigNum(v int64) BigNum {
	return BigNum{Value: big.NewInt(v)}
}

// HelperOp identifies an iterator helper operation kind.
type HelperOp uint8

const (
	HelperMap HelperOp = iota
	HelperFilter
	HelperTake
	HelperDrop
	HelperFlatMap
)

// Value is a tagged JavaScript value.
type Value struct {
	Kind ValueKind
	Bool bool
	Num  float64
	Str  string
	Sym  uint32
	Big  BigNum
	Obj  Id
}

// UndefValue returns the undefined Value.
func UndefValue() Value { return Value{Kind: KindUndef} }

// UninitValue returns the uninitialized sentinel Value (used for constructor checks).
func UninitValue() Value { return Value{Kind: KindUninit} }

// NullValue returns the null Value.
func NullValue() Value { return Value{Kind: KindNull} }

// BoolValue returns a boolean Value.
func BoolValue(b bool) Value { return Value{Kind: KindBool, Bool: b} }

// NumValue returns a numeric Value.
func NumValue(n float64) Value { return Value{Kind: KindNum, Num: n} }

// StrValue returns a string Value.
func StrValue(s string) Value { return Value{Kind: KindStr, Str: s} }

// SymValue returns a symbol Value.
func SymValue(id uint32) Value { return Value{Kind: KindSym, Sym: id} }

// BigValue returns a BigInt Value.
func BigValue(b BigNum) Value { return Value{Kind: KindBig, Big: b} }

// ObjValue returns an object-reference Value.
func ObjValue(id Id) Value { return Value{Kind: KindObj, Obj: id} }

// IsUndef reports whether v is undefined.
func (v Value) IsUndef() bool { return v.Kind == KindUndef }

// IsNull reports whether v is null.
func (v Value) IsNull() bool { return v.Kind == KindNull }

// IsNullish reports whether v is undefined or null.
func (v Value) IsNullish() bool { return v.Kind == KindUndef || v.Kind == KindNull }

// IsObj reports whether v is an object reference.
func (v Value) IsObj() bool { return v.Kind == KindObj }

// Truthy implements JavaScript ToBoolean.
func (v Value) Truthy() bool {
	switch v.Kind {
	case KindUndef, KindUninit, KindNull:
		return false
	case KindBool:
		return v.Bool
	case KindNum:
		return v.Num != 0 && !math.IsNaN(v.Num)
	case KindStr:
		return len(v.Str) > 0
	case KindBig:
		return v.Big.Value != nil && v.Big.Value.Sign() != 0
	default:
		return true
	}
}

// SameValue implements ECMAScript SameValue (Object.is).
func SameValue(a, b Value) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case KindUndef, KindUninit, KindNull:
		return true
	case KindBool:
		return a.Bool == b.Bool
	case KindNum:
		if math.IsNaN(a.Num) && math.IsNaN(b.Num) {
			return true
		}
		if a.Num == 0 && b.Num == 0 {
			return math.Signbit(a.Num) == math.Signbit(b.Num)
		}
		return a.Num == b.Num
	case KindStr:
		return a.Str == b.Str
	case KindSym:
		return a.Sym == b.Sym
	case KindBig:
		if a.Big.Value == nil || b.Big.Value == nil {
			return a.Big.Value == b.Big.Value
		}
		return a.Big.Value.Cmp(b.Big.Value) == 0
	case KindObj:
		return a.Obj == b.Obj
	default:
		return false
	}
}

// SameValueZero implements ECMAScript SameValueZero (Map/Set/TypedArray.includes).
func SameValueZero(a, b Value) bool {
	if a.Kind == KindNum && b.Kind == KindNum {
		if math.IsNaN(a.Num) && math.IsNaN(b.Num) {
			return true
		}
		return a.Num == b.Num
	}
	return SameValue(a, b)
}

// MapKey is a canonical comparable key for Map, Set, WeakMap, and WeakSet tables.
type MapKey struct {
	Kind ValueKind
	Bool bool
	Num  uint64
	Str  string
	Sym  uint32
	Obj  Id
}

// ToMapKey converts a Value into a SameValueZero-canonical MapKey.
func ToMapKey(v Value) MapKey {
	switch v.Kind {
	case KindNum:
		if math.IsNaN(v.Num) {
			return MapKey{Kind: KindNum, Num: math.Float64bits(math.NaN())}
		}
		// Normalize -0 to +0 per SameValueZero.
		n := v.Num + 0
		return MapKey{Kind: KindNum, Num: math.Float64bits(n)}
	case KindBool:
		return MapKey{Kind: KindBool, Bool: v.Bool}
	case KindStr:
		return MapKey{Kind: KindStr, Str: v.Str}
	case KindSym:
		return MapKey{Kind: KindSym, Sym: v.Sym}
	case KindBig:
		s := "0"
		if v.Big.Value != nil {
			s = v.Big.Value.String()
		}
		return MapKey{Kind: KindBig, Str: s}
	case KindObj:
		return MapKey{Kind: KindObj, Obj: v.Obj}
	default:
		return MapKey{Kind: v.Kind}
	}
}

// OrderedEntry holds a single live or deleted slot in an OrderedMap.
type OrderedEntry struct {
	Key     MapKey
	RawKey  Value
	Val     Value
	Deleted bool
}

// OrderedMap preserves insertion order while supporting O(1) lookup, update, and deletion.
type OrderedMap struct {
	Entries []OrderedEntry
	Index   map[MapKey]int
	Live    int
}

// NewOrderedMap creates an empty OrderedMap.
func NewOrderedMap() *OrderedMap {
	return &OrderedMap{Index: make(map[MapKey]int)}
}

// Get returns the value associated with k, if present.
func (m *OrderedMap) Get(k MapKey) (Value, bool) {
	if idx, ok := m.Index[k]; ok {
		return m.Entries[idx].Val, true
	}
	return UndefValue(), false
}

// Has reports whether k is present in the map.
func (m *OrderedMap) Has(k MapKey) bool {
	_, ok := m.Index[k]
	return ok
}

// Set inserts or updates the entry for k.
func (m *OrderedMap) Set(k MapKey, rawKey, val Value) {
	if m.Index == nil {
		m.Index = make(map[MapKey]int)
	}
	if idx, ok := m.Index[k]; ok {
		m.Entries[idx].Val = val
		return
	}
	m.Index[k] = len(m.Entries)
	m.Entries = append(m.Entries, OrderedEntry{Key: k, RawKey: rawKey, Val: val})
	m.Live++
}

// Delete removes k from the map and reports whether it was present.
func (m *OrderedMap) Delete(k MapKey) bool {
	idx, ok := m.Index[k]
	if !ok {
		return false
	}
	delete(m.Index, k)
	m.Entries[idx].Deleted = true
	m.Entries[idx].RawKey = UndefValue()
	m.Entries[idx].Val = UndefValue()
	m.Live--
	return true
}

// Compact removes deleted tombstones when tombstones exceed live entries.
func (m *OrderedMap) Compact() {
	if len(m.Entries) <= m.Live*2 {
		return
	}
	compacted := make([]OrderedEntry, 0, m.Live)
	for _, e := range m.Entries {
		if !e.Deleted {
			m.Index[e.Key] = len(compacted)
			compacted = append(compacted, e)
		}
	}
	m.Entries = compacted
}

// LiveKeys returns all live raw keys in insertion order.
func (m *OrderedMap) LiveKeys() []Value {
	out := make([]Value, 0, m.Live)
	for _, e := range m.Entries {
		if !e.Deleted {
			out = append(out, e.RawKey)
		}
	}
	return out
}

// Elem identifies the element type of an ArrayBuffer, DataView, or TypedArray.
type Elem uint8

const (
	ElemArrayBuffer Elem = iota
	ElemDataView
	ElemInt8
	ElemUint8
	ElemUint8Clamped
	ElemInt16
	ElemUint16
	ElemInt32
	ElemUint32
	ElemFloat16
	ElemFloat32
	ElemFloat64
	ElemBigInt64
	ElemBigUint64
)

// TypedElems lists all typed-array element kinds in canonical registration order.
var TypedElems = []Elem{
	ElemInt8,
	ElemUint8,
	ElemUint8Clamped,
	ElemInt16,
	ElemUint16,
	ElemInt32,
	ElemUint32,
	ElemFloat16,
	ElemFloat32,
	ElemFloat64,
	ElemBigInt64,
	ElemBigUint64,
}

// Name returns the JavaScript constructor/class name for e.
func (e Elem) Name() string {
	switch e {
	case ElemArrayBuffer:
		return "ArrayBuffer"
	case ElemDataView:
		return "DataView"
	case ElemInt8:
		return "Int8Array"
	case ElemUint8:
		return "Uint8Array"
	case ElemUint8Clamped:
		return "Uint8ClampedArray"
	case ElemInt16:
		return "Int16Array"
	case ElemUint16:
		return "Uint16Array"
	case ElemInt32:
		return "Int32Array"
	case ElemUint32:
		return "Uint32Array"
	case ElemFloat16:
		return "Float16Array"
	case ElemFloat32:
		return "Float32Array"
	case ElemFloat64:
		return "Float64Array"
	case ElemBigInt64:
		return "BigInt64Array"
	case ElemBigUint64:
		return "BigUint64Array"
	default:
		return "Uint8Array"
	}
}

// Size returns the byte width of one element for e.
func (e Elem) Size() int {
	switch e {
	case ElemArrayBuffer, ElemDataView, ElemInt8, ElemUint8, ElemUint8Clamped:
		return 1
	case ElemInt16, ElemUint16, ElemFloat16:
		return 2
	case ElemInt32, ElemUint32, ElemFloat32:
		return 4
	case ElemFloat64, ElemBigInt64, ElemBigUint64:
		return 8
	default:
		return 1
	}
}

// IsBigInt reports whether e stores 64-bit BigInt elements.
func (e Elem) IsBigInt() bool {
	return e == ElemBigInt64 || e == ElemBigUint64
}

// Bytes represents an ArrayBuffer, DataView, or TypedArray view over shared byte storage.
type Bytes struct {
	Store    Id
	Start    int
	Len      int
	IsBuffer bool
	Elem     Elem
}

// ByteLen returns the total byte length of the view.
func (b Bytes) ByteLen() int {
	return b.Len * b.Elem.Size()
}

// ToInteger implements ECMAScript ToIntegerOrInfinity for finite and infinite floats.
func ToInteger(n float64) float64 {
	if math.IsNaN(n) || n == 0 {
		return 0
	}
	if math.IsInf(n, 0) {
		return n
	}
	return math.Trunc(n)
}

// ToInt32 implements ECMAScript ToInt32.
func ToInt32(n float64) int32 {
	if math.IsNaN(n) || math.IsInf(n, 0) || n == 0 {
		return 0
	}
	t := math.Mod(math.Trunc(n), 4294967296.0)
	if t < 0 {
		t += 4294967296.0
	}
	return int32(uint32(t))
}

// ToUint32 implements ECMAScript ToUint32.
func ToUint32(n float64) uint32 {
	return uint32(ToInt32(n))
}

// IsJSWhitespace reports whether r is an ECMAScript WhiteSpace or LineTerminator.
func IsJSWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x00A0, 0x1680,
		0x2000, 0x2001, 0x2002, 0x2003, 0x2004, 0x2005, 0x2006, 0x2007, 0x2008, 0x2009, 0x200A,
		0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	default:
		return false
	}
}

// TrimJSWhitespace trims leading and trailing ECMAScript whitespace.
func TrimJSWhitespace(s string) string {
	return strings.TrimFunc(s, IsJSWhitespace)
}

// ParseFloatPrefix implements ECMAScript parseFloat prefix parsing.
func ParseFloatPrefix(s string) float64 {
	t := strings.TrimLeftFunc(s, IsJSWhitespace)
	if t == "" {
		return math.NaN()
	}
	if strings.HasPrefix(t, "Infinity") || strings.HasPrefix(t, "+Infinity") {
		return math.Inf(1)
	}
	if strings.HasPrefix(t, "-Infinity") {
		return math.Inf(-1)
	}
	i := 0
	if t[i] == '+' || t[i] == '-' {
		i++
	}
	digits := false
	for i < len(t) && t[i] >= '0' && t[i] <= '9' {
		i++
		digits = true
	}
	if i < len(t) && t[i] == '.' {
		i++
		for i < len(t) && t[i] >= '0' && t[i] <= '9' {
			i++
			digits = true
		}
	}
	if !digits {
		return math.NaN()
	}
	expStart := i
	if i < len(t) && (t[i] == 'e' || t[i] == 'E') {
		j := i + 1
		if j < len(t) && (t[j] == '+' || t[j] == '-') {
			j++
		}
		expDigits := false
		for j < len(t) && t[j] >= '0' && t[j] <= '9' {
			j++
			expDigits = true
		}
		if expDigits {
			i = j
		} else {
			i = expStart
		}
	}
	v, err := strconv.ParseFloat(t[:i], 64)
	if err != nil {
		// Overflow to +/-Inf is valid in JS parseFloat.
		if numErr, ok := err.(*strconv.NumError); ok && numErr.Err == strconv.ErrRange {
			return v
		}
		return math.NaN()
	}
	return v
}

// FormatNumber formats a float64 using JavaScript number-to-string conventions.
func FormatNumber(n float64) string {
	if math.IsNaN(n) {
		return "NaN"
	}
	if math.IsInf(n, 1) {
		return "Infinity"
	}
	if math.IsInf(n, -1) {
		return "-Infinity"
	}
	if n == 0 {
		return "0"
	}
	return strconv.FormatFloat(n, 'g', -1, 64)
}

// NumberOf converts a primitive Value to float64 per ECMAScript ToNumber.
func NumberOf(v Value) (float64, error) {
	switch v.Kind {
	case KindUndef, KindUninit:
		return math.NaN(), nil
	case KindNull:
		return 0, nil
	case KindBool:
		if v.Bool {
			return 1, nil
		}
		return 0, nil
	case KindNum:
		return v.Num, nil
	case KindStr:
		t := TrimJSWhitespace(v.Str)
		if t == "" {
			return 0, nil
		}
		if t == "Infinity" || t == "+Infinity" {
			return math.Inf(1), nil
		}
		if t == "-Infinity" {
			return math.Inf(-1), nil
		}
		if strings.HasPrefix(t, "0x") || strings.HasPrefix(t, "0X") {
			u, err := strconv.ParseUint(t[2:], 16, 64)
			if err != nil {
				return math.NaN(), nil
			}
			return float64(u), nil
		}
		if strings.HasPrefix(t, "0b") || strings.HasPrefix(t, "0B") {
			u, err := strconv.ParseUint(t[2:], 2, 64)
			if err != nil {
				return math.NaN(), nil
			}
			return float64(u), nil
		}
		if strings.HasPrefix(t, "0o") || strings.HasPrefix(t, "0O") {
			u, err := strconv.ParseUint(t[2:], 8, 64)
			if err != nil {
				return math.NaN(), nil
			}
			return float64(u), nil
		}
		f, err := strconv.ParseFloat(t, 64)
		if err != nil {
			if numErr, ok := err.(*strconv.NumError); ok && numErr.Err == strconv.ErrRange {
				return f, nil
			}
			return math.NaN(), nil
		}
		return f, nil
	case KindSym:
		return 0, fmt.Errorf("TypeError: Cannot convert a Symbol value to a number")
	case KindBig:
		return 0, fmt.Errorf("TypeError: Cannot convert a BigInt value to a number")
	default:
		return math.NaN(), nil
	}
}

// StringOf converts a Value to its string representation.
func StringOf(v Value) (string, error) {
	switch v.Kind {
	case KindUndef, KindUninit:
		return "undefined", nil
	case KindNull:
		return "null", nil
	case KindBool:
		if v.Bool {
			return "true", nil
		}
		return "false", nil
	case KindNum:
		return FormatNumber(v.Num), nil
	case KindStr:
		return v.Str, nil
	case KindBig:
		if v.Big.Value == nil {
			return "0", nil
		}
		return v.Big.Value.String(), nil
	case KindSym:
		return "", fmt.Errorf("TypeError: Cannot convert a Symbol value to a string")
	default:
		return "[object Object]", nil
	}
}

// IsASCII reports whether every byte in s is a 7-bit ASCII character.
func IsASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= unicode.MaxASCII+1 {
			return false
		}
	}
	return true
}
