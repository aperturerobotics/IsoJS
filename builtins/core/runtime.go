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
	// FlagWritable marks a property as writable.
	FlagWritable uint8 = 1 << 0
	// FlagEnumerable marks a property as enumerable.
	FlagEnumerable uint8 = 1 << 1
	// FlagConfigurable marks a property as configurable.
	FlagConfigurable uint8 = 1 << 2

	// DefaultFlags is the attribute set with every flag on.
	DefaultFlags uint8 = FlagWritable | FlagEnumerable | FlagConfigurable
	// FixedFlags is the attribute set with every flag off.
	FixedFlags uint8 = 0
	// HiddenFlags is the attribute set that is writable and configurable but not
	// enumerable.
	HiddenFlags uint8 = FlagWritable | FlagConfigurable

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
	// KindUndef is the undefined value.
	KindUndef ValueKind = iota
	// KindUninit is the uninitialized sentinel used for accessor slots.
	KindUninit
	// KindNull is the null value.
	KindNull
	// KindBool is a boolean value.
	KindBool
	// KindNum is a number value.
	KindNum
	// KindStr is a string value.
	KindStr
	// KindSymbol is a symbol value.
	KindSymbol
	// KindBigInt is a BigInt value.
	KindBigInt
	// KindObj is an object reference.
	KindObj
)

// Value represents a dynamically typed runtime value.
type Value struct {
	// Kind selects which of the other fields holds the value.
	Kind ValueKind
	// Bool holds the value of a KindBool value.
	Bool bool
	// Num holds the value of a KindNum value.
	Num float64
	// Str is the interned string ID of a KindStr value.
	Str StrID
	// Symbol is the ID of a KindSymbol value.
	Symbol uint32
	// BigInt is the text of a KindBigInt value.
	BigInt string
	// ObjID is the object ID of a KindObj value.
	ObjID ID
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
	// FastMathNone is the tag of functions that have no fast-path dispatch.
	FastMathNone FastMath = iota
)

// NativeFunc is the signature for native built-in functions.
type NativeFunc func(vm *VM, this Value, args []Value, callee ID) (Value, error)

// ObjKind discriminates heap object representations.
type ObjKind uint8

const (
	// ObjOrdinary is a plain object.
	ObjOrdinary ObjKind = iota
	// ObjArray is an array.
	ObjArray
	// ObjNative is a native function.
	ObjNative
	// ObjClosure is a closure.
	ObjClosure
	// ObjBound is a bound function.
	ObjBound
	// ObjDate is a date.
	ObjDate
	// ObjRegExp is a regular expression.
	ObjRegExp
	// ObjBytes is a bytes object: an ArrayBuffer, DataView, typed array or Buffer.
	ObjBytes
	// ObjError is an error.
	ObjError
	// ObjNamespace is a namespace reference.
	ObjNamespace
	// ObjPromise is a promise.
	ObjPromise
	// ObjGenerator is a generator.
	ObjGenerator
	// ObjArrayIter is an array iterator.
	ObjArrayIter
	// ObjMapIter is a map iterator.
	ObjMapIter
	// ObjStrIter is a string iterator.
	ObjStrIter
	// ObjListIter is a list iterator over a snapshot of items.
	ObjListIter
	// ObjURL is a URL.
	ObjURL
	// ObjSearchParams is a URLSearchParams.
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
	// HintDefault leaves the preferred primitive type to the conversion.
	HintDefault Hint = iota
	// HintNumber prefers a number.
	HintNumber
	// HintString prefers a string.
	HintString
)

// Frame provides the native frame interface used by ConvertCatching.
type Frame interface {
	// Base returns the frame's base index into the VM stack.
	Base() int
	// Convert starts converting v to a primitive using hint and returns the
	// resulting step.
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
	// Return the fixed text for NaN, the infinities and zero.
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
