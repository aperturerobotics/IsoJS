// Package rt provides the core value representation, object heap,
// ordered collections, and virtual machine state shared by built-in modules.
package rt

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
	// SymIterator is the identifier of Symbol.iterator.
	SymIterator uint32 = 1
	// SymAsyncIterator is the identifier of Symbol.asyncIterator.
	SymAsyncIterator uint32 = 2
	// SymToStringTag is the identifier of Symbol.toStringTag.
	SymToStringTag uint32 = 3
)

// ValueKind discriminates JavaScript values stored in a Value.
type ValueKind uint8

const (
	// KindUndef is the undefined value.
	KindUndef ValueKind = iota
	// KindUninit is the uninitialized receiver sentinel passed to constructor
	// calls.
	KindUninit
	// KindNull is the null value.
	KindNull
	// KindBool is a boolean.
	KindBool
	// KindNum is a number.
	KindNum
	// KindStr is a string.
	KindStr
	// KindSym is a symbol, identified by Sym.
	KindSym
	// KindBig is a BigInt, held in Big.
	KindBig
	// KindObj is an object reference.
	KindObj
)

// HelperOp identifies an iterator helper operation kind.
type HelperOp uint8

const (
	// HelperMap applies a mapper to each value.
	HelperMap HelperOp = iota
	// HelperFilter keeps the values for which the predicate is truthy.
	HelperFilter
	// HelperTake stops after a limit of values.
	HelperTake
	// HelperDrop skips a limit of leading values.
	HelperDrop
	// HelperFlatMap flattens the iterables the mapper returns.
	HelperFlatMap
)

// Value is a tagged JavaScript value.
type Value struct {
	// Kind is the tag that selects which other fields are meaningful.
	Kind ValueKind
	// Bool holds the value of a KindBool value.
	Bool bool
	// Num holds the value of a KindNum value.
	Num float64
	// Str holds the text of a KindStr value.
	Str string
	// Sym holds the identifier of a KindSym value.
	Sym uint32
	// Big holds the integer of a KindBig value.
	Big BigNum
	// Obj holds the heap id of a KindObj value.
	Obj Id
}

// Elem identifies the element type of an ArrayBuffer, DataView, or TypedArray.
type Elem uint8

const (
	// ElemArrayBuffer is an ArrayBuffer.
	ElemArrayBuffer Elem = iota
	// ElemDataView is a DataView.
	ElemDataView
	// ElemInt8 is an Int8Array.
	ElemInt8
	// ElemUint8 is a Uint8Array.
	ElemUint8
	// ElemUint8Clamped is a Uint8ClampedArray.
	ElemUint8Clamped
	// ElemInt16 is an Int16Array.
	ElemInt16
	// ElemUint16 is a Uint16Array.
	ElemUint16
	// ElemInt32 is an Int32Array.
	ElemInt32
	// ElemUint32 is a Uint32Array.
	ElemUint32
	// ElemFloat16 is a Float16Array.
	ElemFloat16
	// ElemFloat32 is a Float32Array.
	ElemFloat32
	// ElemFloat64 is a Float64Array.
	ElemFloat64
	// ElemBigInt64 is a BigInt64Array.
	ElemBigInt64
	// ElemBigUint64 is a BigUint64Array.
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
