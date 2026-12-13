// Package core implements the core built-in prototypes, constructors,
// lazy module loading, value coercions, diagnostics, and accessor dispatch.
package core

import (
	"math"
	"strconv"
	"strings"

	psstrings "github.com/aperturerobotics/isojs/strings"
)

// ID identifies an allocated object on the VM heap.
type ID uint32

// Atom identifies an interned property key or identifier string.
type Atom uint32

// StrID identifies an interned runtime string value.
type StrID uint32

// Property attribute flags stored on object property descriptors.
const (
	FlagWritable     uint8 = 1 << 0
	FlagEnumerable   uint8 = 1 << 1
	FlagConfigurable uint8 = 1 << 2

	DefaultFlags uint8 = FlagWritable | FlagEnumerable | FlagConfigurable
	FixedFlags   uint8 = 0
	HiddenFlags  uint8 = FlagWritable | FlagConfigurable

	// NotCallback marks native functions that callback sites reject.
	NotCallback uint32 = 1 << 0

	// MaxStringLen caps constructed string lengths during coercion.
	MaxStringLen = 1 << 28

	// ThrewPC is the handler PC sentinel used when native conversions catch throws.
	ThrewPC uint32 = math.MaxUint32
)

// ValueKind discriminates runtime JS values.
type ValueKind uint8

const (
	KindUndef ValueKind = iota
	KindUninit
	KindNull
	KindBool
	KindNum
	KindStr
	KindSymbol
	KindBigInt
	KindObj
)

// Value represents a dynamically typed runtime value.
type Value struct {
	Kind   ValueKind
	Bool   bool
	Num    float64
	Str    StrID
	Symbol uint32
	BigInt string
	ObjID  ID
}

// UndefValue returns the undefined value.
func UndefValue() Value { return Value{Kind: KindUndef} }

// UninitValue returns the uninitialized sentinel value used for accessor slots.
func UninitValue() Value { return Value{Kind: KindUninit} }

// NullValue returns the null value.
func NullValue() Value { return Value{Kind: KindNull} }

// BoolValue returns a boolean value.
func BoolValue(b bool) Value { return Value{Kind: KindBool, Bool: b} }

// NumValue returns a numeric value.
func NumValue(n float64) Value { return Value{Kind: KindNum, Num: n} }

// StrValue returns a string value referencing an interned string ID.
func StrValue(s StrID) Value { return Value{Kind: KindStr, Str: s} }

// SymbolValue returns a symbol value.
func SymbolValue(id uint32) Value { return Value{Kind: KindSymbol, Symbol: id} }

// BigIntValue returns a BigInt value.
func BigIntValue(text string) Value { return Value{Kind: KindBigInt, BigInt: text} }

// ObjValue returns an object reference value.
func ObjValue(id ID) Value { return Value{Kind: KindObj, ObjID: id} }

// AsObj extracts the object ID when the value is an object.
func (v Value) AsObj() (ID, bool) {
	if v.Kind == KindObj {
		return v.ObjID, true
	}
	return 0, false
}

// FastMath identifies native math functions eligible for fast-path dispatch.
type FastMath uint8

const (
	FastMathNone FastMath = iota
)

// NativeFunc is the signature for native built-in functions.
type NativeFunc func(vm *VM, this Value, args []Value, callee ID) (Value, error)

// ObjKind discriminates heap object representations.
type ObjKind uint8

const (
	ObjOrdinary ObjKind = iota
	ObjArray
	ObjNative
	ObjClosure
	ObjBound
	ObjDate
	ObjRegExp
	ObjBytes
	ObjError
	ObjNamespace
	ObjPromise
	ObjGenerator
	ObjArrayIter
	ObjMapIter
	ObjStrIter
	ObjListIter
	ObjURL
	ObjSearchParams
)

// InitNames interns all standard cached names into atoms.
func InitNames(atoms *Strings) Names {
	return Names{
		Length:      atoms.InternStatic("length"),
		Buffer:      atoms.InternStatic("buffer"),
		Prototype:   atoms.InternStatic("prototype"),
		Constructor: atoms.InternStatic("constructor"),
		Value:       atoms.InternStatic("value"),
		Done:        atoms.InternStatic("done"),
		Name:        atoms.InternStatic("name"),
		Message:     atoms.InternStatic("message"),
		Description: atoms.InternStatic("description"),
	}
}

// Hint guides primitive conversion for ConvertCatching.
type Hint uint8

const (
	HintDefault Hint = iota
	HintNumber
	HintString
)

// Frame provides the native frame interface used by ConvertCatching.
type Frame interface {
	Base() int
	Convert(vm *VM, v Value, hint Hint) (Step, error)
}

// NewScratchVM creates an uninitialized VM ready for Setup.
func NewScratchVM() *VM {
	atoms := NewStrings()
	names := InitNames(&atoms)
	return &VM{
		Atoms:     atoms,
		Heap:      NewHeap(0),
		Names:     names,
		GlobalMap: make(map[Atom]Value),
		Hooks:     DefaultModuleHooks(),
	}
}

func formatJSNumber(n float64) string {
	switch {
	case math.IsNaN(n):
		return "NaN"
	case math.IsInf(n, 1):
		return "Infinity"
	case math.IsInf(n, -1):
		return "-Infinity"
	case n == 0:
		return "0"
	}

	// JS uses plain decimal notation for magnitudes in [1e-6, 1e21) and exponent form otherwise.
	magnitude := math.Abs(n)
	if magnitude >= jsMinDecimal && magnitude < jsMaxDecimal {
		return strconv.FormatFloat(n, 'f', -1, 64)
	}
	text := strconv.FormatFloat(n, 'e', -1, 64)
	mantissa, exponent, _ := strings.Cut(text, "e")
	sign := exponent[:1]
	digits := strings.TrimLeft(exponent[1:], "0")
	return mantissa + "e" + sign + digits
}

// Decimal-notation bounds used by JS Number::toString.
const (
	jsMinDecimal = 1e-6
	jsMaxDecimal = 1e21
)

// ExternalText normalizes a string for external presentation by replacing
// invalid UTF-8 sequences with U+FFFD and escaping carrier mark runes.
func ExternalText(s string) string {
	return psstrings.ExternalText(strings.ToValidUTF8(s, "\uFFFD"))
}
