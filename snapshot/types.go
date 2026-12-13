package snapshot

import (
	"math"
)

// PackageVersion is the build version embedded in snapshot build identifiers.
const PackageVersion = "0.1.0"

// MaxValueDepthLimit bounds the maximum nesting depth accepted for host values.
const MaxValueDepthLimit = 1024

// SymLast is the highest reserved symbol atom identifier.
// Atom identifiers greater than SymLast represent string property keys.
const SymLast Atom = 64

// ID identifies an object in a VM heap.
type ID uint32

// Atom identifies an interned string or symbol in a VM string table.
type Atom uint32

// StrID identifies a string buffer in a VM string table.
type StrID uint32

// ValueKind discriminates the runtime representation of a JS Value.
type ValueKind uint8

const (
	ValUndef ValueKind = iota
	ValNull
	ValBool
	ValNum
	ValStr
	ValObj
	ValSym
	ValBig
	ValUninit
)

// Value represents a tagged runtime value in the VM.
type Value struct {
	Kind ValueKind
	Bool bool
	Num  float64
	U32  uint32
}

// UndefValue returns the undefined Value.
func UndefValue() Value { return Value{Kind: ValUndef} }

// NullValue returns the null Value.
func NullValue() Value { return Value{Kind: ValNull} }

// BoolValue returns a boolean Value.
func BoolValue(b bool) Value { return Value{Kind: ValBool, Bool: b} }

// NumValue returns a numeric Value.
func NumValue(n float64) Value { return Value{Kind: ValNum, Num: n} }

// StrValue returns a string-reference Value.
func StrValue(id StrID) Value { return Value{Kind: ValStr, U32: uint32(id)} }

// ObjValue returns an object-reference Value.
func ObjValue(id ID) Value { return Value{Kind: ValObj, U32: uint32(id)} }

// SymValue returns a symbol Value.
func SymValue(id Atom) Value { return Value{Kind: ValSym, U32: uint32(id)} }

// BigValue returns a BigInt-reference Value.
func BigValue(id uint32) Value { return Value{Kind: ValBig, U32: id} }

// UninitValue returns the uninitialized TDZ sentinel Value.
func UninitValue() Value { return Value{Kind: ValUninit} }

// Equal reports whether two Values are bitwise equal (treating NaNs as equal).
func (v Value) Equal(other Value) bool {
	if v.Kind != other.Kind {
		return false
	}
	switch v.Kind {
	case ValBool:
		return v.Bool == other.Bool
	case ValNum:
		if math.IsNaN(v.Num) && math.IsNaN(other.Num) {
			return true
		}
		return math.Float64bits(v.Num) == math.Float64bits(other.Num)
	case ValStr, ValObj, ValSym, ValBig:
		return v.U32 == other.U32
	default:
		return true
	}
}

// FreshStrings creates a Strings table initialized with built-in symbol slots.
func FreshStrings() *Strings {
	return &Strings{
		Bufs:      make([]SavedStr, 0, 16),
		Atoms:     make([]string, 0, 16),
		AtomIndex: make(map[string]Atom, 16),
	}
}

// DiagnosticKind classifies runtime or compilation diagnostics.
type DiagnosticKind string

const (
	DiagnosticSyntaxError      DiagnosticKind = "SyntaxError"
	DiagnosticTypeError        DiagnosticKind = "TypeError"
	DiagnosticReferenceError   DiagnosticKind = "ReferenceError"
	DiagnosticRangeError       DiagnosticKind = "RangeError"
	DiagnosticExecutionFailure DiagnosticKind = "ExecutionFailure"
)

// Clock selects the time source for execution limits.
type Clock uint8

const (
	ClockWall Clock = iota
	ClockThreadCPU
)

// OpKind identifies a bytecode instruction opcode.
type OpKind uint8

const (
	OpNop OpKind = iota
	OpLoadConst
	OpGetProp
	OpSetProp
	OpGetMethod
	OpGetPropLocal
	OpCall
	OpReturn
	OpThrow
)

// ObjKind discriminates the internal payload of a heap object.
type ObjKind uint8

const (
	KindPlain ObjKind = iota
	KindArray
	KindClosure
	KindNative
	KindMap
	KindSet
	KindWeakMap
	KindWeakSet
	KindRegExp
	KindDate
	KindURL
	KindHeaders
	KindTypedArray
	KindArrayBuffer
	KindError
	KindBound
	KindPromise
	KindGenerator
	KindNamespace
	KindHostFn
	KindBigIntObj
)

// PromiseState identifies the state of a JS Promise.
type PromiseState uint8

const (
	PromisePending PromiseState = iota
	PromiseFulfilled
	PromiseRejected
)

// DefaultHeapChunkSize is the default slab size for heap allocations.
const DefaultHeapChunkSize = 64

// FromBootHeap clones a BootImage's flattened object slice into an independent Heap.
func FromBootHeap(objs []Obj, weak bool) Heap {
	cloned := make([]Obj, len(objs))
	for i, o := range objs {
		cloned[i] = o.Clone()
	}
	return Heap{
		Objs:      cloned,
		ChunkSize: DefaultHeapChunkSize,
		Weak:      weak,
	}
}

func defaultNatives() []NativeFn {
	return []NativeFn{
		{Name: "Object.keys"},
		{Name: "Object.values"},
		{Name: "Array.isArray"},
		{Name: "Boolean.prototype.toString"},
		{Name: "Boolean.prototype.valueOf"},
		{Name: "Number.isNaN"},
		{Name: "JSON.parse"},
		{Name: "JSON.stringify"},
	}
}
