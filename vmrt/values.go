// Package vmrt provides core value representations, host-boundary data
// types, heap objects, native execution frames, and VM state for Isojs.
package vmrt

import (
	pstr "github.com/aperturerobotics/isojs/strings"
)

// ID identifies a heap-allocated object or BigInt slot.
type ID = uint32

// MaxStringLen is the maximum permitted length of a runtime string in UTF-16 units.
const MaxStringLen = 1 << 24

// ValueTag discriminates runtime Value variants.
type ValueTag uint8

const (
	// ValUndef is the undefined value.
	ValUndef ValueTag = iota
	// ValUninit is a binding that is not yet initialized.
	ValUninit
	// ValNull is the null value.
	ValNull
	// ValBool is a boolean.
	ValBool
	// ValNum is a number.
	ValNum
	// ValStr is a string.
	ValStr
	// ValSym is a symbol.
	ValSym
	// ValBig is a BigInt.
	ValBig
	// ValObj is an object reference.
	ValObj
)

// Value is an immutable, copyable runtime value.
type Value struct {
	// Tag selects which of the other fields holds the value.
	Tag ValueTag
	// B is the value of a ValBool value.
	B bool
	// Num is the value of a ValNum value.
	Num float64
	// ID is the string, symbol, BigInt or object identifier.
	ID uint32
}

// Undef returns the undefined value.
func Undef() Value { return Value{Tag: ValUndef} }

// Uninit returns the uninitialized binding marker.
func Uninit() Value { return Value{Tag: ValUninit} }

// Null returns the null value.
func Null() Value { return Value{Tag: ValNull} }

// BoolVal returns a boolean value.
func BoolVal(b bool) Value { return Value{Tag: ValBool, B: b} }

// NumVal returns a number value.
func NumVal(n float64) Value { return Value{Tag: ValNum, Num: n} }

// StrVal returns a string value for id.
func StrVal(id pstr.StrID) Value {
	return Value{Tag: ValStr, ID: uint32(id)}
}

// ObjVal returns an object reference to id.
func ObjVal(id ID) Value { return Value{Tag: ValObj, ID: id} }

// IsNullish reports whether v is undefined, uninitialized, or null.
func (v Value) IsNullish() bool {
	return v.Tag == ValUndef || v.Tag == ValUninit || v.Tag == ValNull
}

// AsNum returns the numeric payload if v is a number.
func (v Value) AsNum() (float64, bool) {
	if v.Tag == ValNum {
		return v.Num, true
	}
	return 0, false
}

// AsObj returns the object ID if v is an object reference.
func (v Value) AsObj() (ID, bool) {
	if v.Tag == ValObj {
		return v.ID, true
	}
	return 0, false
}

// PackSlot wraps a Value into a stack Slot.
func PackSlot(v Value) Slot { return Slot{v: v} }

// DataTag discriminates host-boundary Data values.
type DataTag uint8

const (
	// DataNull is the null value.
	DataNull DataTag = iota
	// DataBool is a boolean.
	DataBool
	// DataNumber is a number.
	DataNumber
	// DataString is a string.
	DataString
	// DataArray is an array.
	DataArray
	// DataObject is an object.
	DataObject
	// DataFunctionMarker is a placeholder for a function.
	DataFunctionMarker
)

// Capability contract enums shared across runtime subsystems.
type (
	// AsyncPhase is where an async generator's body stands between requests.
	AsyncPhase uint8
	// CombKind selects a promise combinator.
	CombKind uint8
	// FastMath identifies a native math function eligible for fast path dispatch.
	FastMath uint8
	// GenState is the state of a generator.
	GenState uint8
	// Items reserves the name of an item list enum that this package defines no
	// values for.
	Items uint8
	// IterKind identifies how an iterator is opened.
	IterKind uint8
	// MapKey reserves the name of a map key enum that this package defines no
	// values for.
	MapKey uint8
	// PromiseState is the settlement state of a promise.
	PromiseState uint8
	// Code reserves the name of a code enum that this package defines no values
	// for.
	Code uint8
	// Exit reserves the name of an exit enum that this package defines no values
	// for.
	Exit uint8
	// FrameKind identifies what a call frame runs.
	FrameKind uint8
	// Job reserves the name of a job enum that this package defines no values for.
	Job uint8
	// Reaction reserves the name of a reaction enum that this package defines no
	// values for.
	Reaction uint8
	// Resume reserves the name of a resume enum that this package defines no
	// values for.
	Resume uint8
	// TranslateFunctions says how program functions cross the host boundary.
	TranslateFunctions uint8
	// TranslatePromises says how program promises cross the host boundary.
	TranslatePromises uint8
)

// KindTag discriminates heap object representations.
type KindTag uint8

const (
	// KindOrdinary is a plain object.
	KindOrdinary KindTag = iota
	// KindArray is an array.
	KindArray
	// KindSet is a Set.
	KindSet
	// KindMap is a Map.
	KindMap
	// KindError is an error object.
	KindError
	// KindPromise is a promise.
	KindPromise
	// KindClosure is a program function.
	KindClosure
	// KindNative is a native function.
	KindNative
	// KindBound is a bound function.
	KindBound
	// KindNamespace is a module namespace object.
	KindNamespace
	// KindArguments is an arguments object.
	KindArguments
	// KindHostItems is a list of items from the host.
	KindHostItems
	// KindHeaders is a Headers object.
	KindHeaders
	// KindArrayIter is an array iterator.
	KindArrayIter
	// KindMapIter is a Map or Set iterator.
	KindMapIter
	// KindStrIter is a string iterator.
	KindStrIter
	// KindListIter is a list iterator.
	KindListIter
	// KindGenerator is a generator.
	KindGenerator
	// KindIterHelper is an iterator helper.
	KindIterHelper
	// KindExoticIter is an iterator of an exotic object.
	KindExoticIter
)

// Object flags.
const (
	// FlagAccessors marks an object on which an accessor property was defined.
	FlagAccessors uint32 = 1 << 0
	// FlagSparse marks an array too long for its items, whose other elements are
	// own properties.
	FlagSparse uint32 = 1 << 1
)

// Property flags.
const (
	// PropEnumerable marks an enumerable property.
	PropEnumerable uint8 = 1 << 0
	// PropAccessor marks an accessor property.
	PropAccessor uint8 = 1 << 1
)

// NativeFn is a host-provided or built-in callable invoked by the VM.
type NativeFn func(vm *VM, this Value, args []Value) (Value, *Value)

// SymbolText formats a well-known symbol atom for console output.
func SymbolText(a pstr.Atom) string {
	switch a {
	case pstr.SymIterator:
		return "Symbol(Symbol.iterator)"
	case pstr.SymAsyncIterator:
		return "Symbol(Symbol.asyncIterator)"
	case pstr.SymToPrimitive:
		return "Symbol(Symbol.toPrimitive)"
	case pstr.SymToStringTag:
		return "Symbol(Symbol.toStringTag)"
	default:
		return "Symbol()"
	}
}
