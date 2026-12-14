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

// ---------- heap ----------

// ---------- property definition ----------

// ---------- property access ----------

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

// ---------- iteration ----------

// ---------- small helpers ----------
