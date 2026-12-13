// Package strbuiltin implements the ECMAScript String, Number, and Math
// built-ins on top of a small, self-contained object model.
//
// The package defines its own VM: a heap of objects, native functions,
// ECMAScript type conversions, property access, iteration, and RegExp
// objects. Setup installs the String, Number, and Math globals on a VM
// created with NewVM.
//
// Strings are held as Go strings in WTF-8: UTF-8 in which an unpaired
// surrogate code unit is stored as its three-byte generalized UTF-8 form.
// Every operation that ECMAScript defines over UTF-16 code units (length,
// indexing, slicing, searching) is computed over code units, so lone
// surrogates survive round trips intact.
package strbuiltin

import (
	"errors"
	"math/big"
)

// Default resource limits for strings and arrays the built-ins create.
const (
	// DefaultMaxStringLength is the default longest string, in storage units, a built-in may produce.
	DefaultMaxStringLength = 1 << 24
	// DefaultMaxArrayLength is the default longest array a built-in may produce or read.
	DefaultMaxArrayLength = 10_000_000
)

// ObjID identifies an object on the VM heap. Zero is never a valid object.
type ObjID uint32

// ValueKind tags the runtime representation of a Value.
type ValueKind uint8

// Value kinds.
const (
	// KindUndef is the undefined value.
	KindUndef ValueKind = iota
	// KindUninit is the receiver a constructor sees when it is invoked with new.
	KindUninit
	// KindNull is the null value.
	KindNull
	// KindBool is a boolean.
	KindBool
	// KindNum is a number.
	KindNum
	// KindStr is a string.
	KindStr
	// KindBig is a BigInt.
	KindBig
	// KindSym is a symbol.
	KindSym
	// KindObj is a reference to an object.
	KindObj
)

// Symbol is a unique symbol value. Symbols compare by identity.
type Symbol struct {
	// Description is the text describing the symbol.
	Description string
}

// Well-known symbols shared by every VM.
var (
	// SymbolIterator is Symbol.iterator.
	SymbolIterator = &Symbol{Description: "Symbol.iterator"}
	// SymbolToPrimitive is Symbol.toPrimitive.
	SymbolToPrimitive = &Symbol{Description: "Symbol.toPrimitive"}
)

// Undefined returns the undefined value.
func Undefined() Value { return Value{Kind: KindUndef} }

// Uninit returns the receiver marker of a constructor call with new.
func Uninit() Value { return Value{Kind: KindUninit} }

// Null returns the null value.
func Null() Value { return Value{Kind: KindNull} }

// BoolValue returns a boolean value.
func BoolValue(b bool) Value { return Value{Kind: KindBool, Bool: b} }

// NumberValue returns a number value.
func NumberValue(n float64) Value { return Value{Kind: KindNum, Num: n} }

// StringValue returns a string value holding s (WTF-8).
func StringValue(s string) Value { return Value{Kind: KindStr, Str: s} }

// BigIntValue returns a BigInt value. The value takes ownership of b.
func BigIntValue(b *big.Int) Value { return Value{Kind: KindBig, Big: b} }

// SymbolValue returns a symbol value.
func SymbolValue(s *Symbol) Value { return Value{Kind: KindSym, Sym: s} }

// ObjectValue returns a reference to the object id.
func ObjectValue(id ObjID) Value { return Value{Kind: KindObj, Obj: id} }

// Key returns the property key for a string name.
func Key(name string) PropKey { return PropKey{Name: name} }

// SymKey returns the property key for a symbol.
func SymKey(s *Symbol) PropKey { return PropKey{Sym: s} }

// ObjKind discriminates the internal slots an object carries.
type ObjKind uint8

// Object kinds.
const (
	// ObjOrdinary is a plain object with no internal slots.
	ObjOrdinary ObjKind = iota
	// ObjArray is an array, which holds Items.
	ObjArray
	// ObjFunction is a function, which holds Fn.
	ObjFunction
	// ObjRegExp is a RegExp, which holds RegExp.
	ObjRegExp
	// ObjPromise is a promise, which conversions keep and data sites refuse.
	ObjPromise
	// ObjNamespace is a namespace object, which conversions keep and data sites
	// refuse.
	ObjNamespace
	// ObjDate is a Date, which holds Time.
	ObjDate
	// ObjStringIterator is a string iterator, which holds its text and position.
	ObjStringIterator
	// ObjArrayIterator is an array iterator, which holds its target and position.
	ObjArrayIterator
)

// NativeFunc is the signature of a native function. A constructor call with
// new passes Uninit() as this; callee is the function object being invoked.
type NativeFunc func(vm *VM, this Value, args []Value, callee ObjID) (Value, error)

// RandomSource supplies Math.random values in [0, 1).
type RandomSource interface {
	// NextFloat64 returns the next number in [0, 1), or an error when the source
	// fails.
	NextFloat64() (float64, error)
}

// defaultRNGSeed is the initial non-zero state of the fallback random generator.
const defaultRNGSeed uint64 = 0x9e3779b97f4a7c15

// ---------- heap ----------

// ---------- property definition ----------

// ---------- property access ----------

func describeNullish(v Value) string {
	if v.Kind == KindNull {
		return "null"
	}
	return "undefined"
}

// arrayIndex parses a canonical array index key.
func arrayIndex(key PropKey) (int, bool) {
	// Reject symbol keys, empty keys, keys longer than ten digits, and leading
	// zeros; otherwise read the decimal digits.
	s := key.Name
	if key.Sym != nil || s == "" || len(s) > 10 || (len(s) > 1 && s[0] == '0') {
		return 0, false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, true
}

// ---------- calls ----------

// ---------- errors ----------

// Error names of the errors built-ins throw.
const (
	// ErrorName is the name of a generic error.
	ErrorName = "Error"
	// TypeErrorName is the name of a type error.
	TypeErrorName = "TypeError"
	// RangeErrorName is the name of a range error.
	RangeErrorName = "RangeError"
	// SyntaxErrorName is the name of a syntax error.
	SyntaxErrorName = "SyntaxError"
	// InvalidDataValueName is the name of the error for a value that is not data.
	InvalidDataValueName = "InvalidDataValue"
)

// ErrorNameOf returns the name of err if it is a *JSError, else the empty string.
func ErrorNameOf(err error) string {
	var je *JSError
	if errors.As(err, &je) {
		return je.Name
	}
	return ""
}

// ---------- type conversions ----------

// Hint selects the preferred primitive type of ToPrimitive.
type Hint uint8

// Conversion hints.
const (
	// HintDefault selects the default conversion, which suits the value itself.
	HintDefault Hint = iota
	// HintNumber selects conversion to a number.
	HintNumber
	// HintString selects conversion to a string.
	HintString
)

// String returns the name of the hint as it appears in messages.
func (h Hint) String() string {
	switch h {
	case HintNumber:
		return "number"
	case HintString:
		return "string"
	default:
		return "default"
	}
}

func objectToString(vm *VM, this Value, _ []Value, _ ObjID) (Value, error) {
	switch this.Kind {
	case KindUndef, KindUninit:
		return StringValue("[object Undefined]"), nil
	case KindNull:
		return StringValue("[object Null]"), nil
	}
	if o := vm.objectOf(this); o != nil && o.Kind == ObjArray {
		return StringValue("[object Array]"), nil
	}
	return StringValue("[object Object]"), nil
}

// ---------- iteration ----------

func arrayValues(vm *VM, this Value, _ []Value, _ ObjID) (Value, error) {
	o := vm.objectOf(this)
	if o == nil || o.Kind != ObjArray {
		return Undefined(), vm.TypeError("Array.prototype.values called on incompatible receiver.")
	}
	return vm.NewArrayIterator(this.Obj), nil
}

func arrayIteratorNext(vm *VM, this Value, _ []Value, _ ObjID) (Value, error) {
	// Check the receiver, end the iteration when the target is gone or exhausted,
	// and otherwise yield the next element.
	it := vm.objectOf(this)
	if it == nil || it.Kind != ObjArrayIterator {
		return Undefined(), vm.TypeError("next method called on incompatible receiver.")
	}
	target := vm.Object(it.iterTarget)
	if target == nil || it.iterPos >= len(target.Items) {
		it.iterTarget = 0
		return vm.IterResult(Undefined(), true), nil
	}
	v := target.Items[it.iterPos]
	it.iterPos++
	return vm.IterResult(v, false), nil
}

func stringIteratorNext(vm *VM, this Value, _ []Value, _ ObjID) (Value, error) {
	// Check the receiver, end the iteration at the end of the text, and otherwise
	// yield the next code point as a string.
	it := vm.objectOf(this)
	if it == nil || it.Kind != ObjStringIterator {
		return Undefined(), vm.TypeError("next method called on incompatible receiver.")
	}
	if it.iterPos >= len(it.iterText) {
		return vm.IterResult(Undefined(), true), nil
	}
	_, size := decodeWTF8(it.iterText[it.iterPos:])
	piece := it.iterText[it.iterPos : it.iterPos+size]
	it.iterPos += size
	return vm.IterResult(StringValue(piece), false), nil
}

// errStopIteration ends an Iterate loop early without an error.
var errStopIteration = errors.New("stop iteration")

// ---------- small helpers ----------

// arg returns args[i], or undefined past the end.
func arg(args []Value, i int) Value {
	if i < len(args) {
		return args[i]
	}
	return Undefined()
}

func bigText(b *big.Int) string {
	if b == nil {
		return "0"
	}
	return b.String()
}

// bigToFloat converts a BigInt to the nearest number, ties to even.
func bigToFloat(b *big.Int) float64 {
	if b == nil {
		return 0
	}
	f, _ := new(big.Float).SetInt(b).Float64()
	return f
}
