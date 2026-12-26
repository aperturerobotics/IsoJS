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
	// ValUndef is undefined.
	ValUndef ValueKind = iota
	// ValNull is null.
	ValNull
	// ValBool is a boolean stored in Bool.
	ValBool
	// ValNum is a number stored in Num.
	ValNum
	// ValStr is a string; U32 is its string buffer id.
	ValStr
	// ValObj is an object; U32 is its heap id.
	ValObj
	// ValSym is a symbol; U32 is its atom.
	ValSym
	// ValBig is a BigInt; U32 is its index in the BigInt intern table.
	ValBig
	// ValUninit is the uninitialized marker for temporal dead zone bindings and array holes.
	ValUninit
)

// Value represents a tagged runtime value in the VM.
type Value struct {
	// Kind selects which of the remaining fields holds the payload.
	Kind ValueKind
	// Bool is the payload when Kind is ValBool.
	Bool bool
	// Num is the payload when Kind is ValNum.
	Num float64
	// U32 is the identifier payload of strings, objects, symbols and BigInts.
	U32 uint32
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
	// DiagnosticSyntaxError is a parse error.
	DiagnosticSyntaxError DiagnosticKind = "SyntaxError"
	// DiagnosticTypeError is a type error.
	DiagnosticTypeError DiagnosticKind = "TypeError"
	// DiagnosticReferenceError is a reference to an undeclared name.
	DiagnosticReferenceError DiagnosticKind = "ReferenceError"
	// DiagnosticRangeError is a value outside the allowed range.
	DiagnosticRangeError DiagnosticKind = "RangeError"
	// DiagnosticExecutionFailure is a failure that stopped execution.
	DiagnosticExecutionFailure DiagnosticKind = "ExecutionFailure"
)

// Clock selects the time source for execution limits.
type Clock uint8

const (
	// ClockWall measures elapsed wall clock time.
	ClockWall Clock = iota
	// ClockThreadCPU measures CPU time consumed by the executing thread.
	ClockThreadCPU
)

// OpKind identifies a bytecode instruction opcode.
type OpKind uint8

const (
	// OpNop does nothing.
	OpNop OpKind = iota
	// OpLoadConst pushes a constant.
	OpLoadConst
	// OpGetProp reads a property.
	OpGetProp
	// OpSetProp writes a property.
	OpSetProp
	// OpGetMethod reads a property for a method call.
	OpGetMethod
	// OpGetPropLocal reads a property of a local variable.
	OpGetPropLocal
	// OpCall calls a function.
	OpCall
	// OpReturn returns from the current function.
	OpReturn
	// OpThrow throws the top of the stack.
	OpThrow
)

// ObjKind discriminates the internal payload of a heap object.
type ObjKind uint8

const (
	// KindPlain is an ordinary object.
	KindPlain ObjKind = iota
	// KindArray is an array.
	KindArray
	// KindClosure is a compiled function.
	KindClosure
	// KindNative is a native function.
	KindNative
	// KindMap is a Map.
	KindMap
	// KindSet is a Set.
	KindSet
	// KindWeakMap is a WeakMap.
	KindWeakMap
	// KindWeakSet is a WeakSet.
	KindWeakSet
	// KindRegExp is a regular expression.
	KindRegExp
	// KindDate is a Date.
	KindDate
	// KindURL is a URL.
	KindURL
	// KindHeaders is a Headers.
	KindHeaders
	// KindTypedArray is a typed array view.
	KindTypedArray
	// KindArrayBuffer is an ArrayBuffer.
	KindArrayBuffer
	// KindError is an error object.
	KindError
	// KindBound is a bound function.
	KindBound
	// KindPromise is a promise.
	KindPromise
	// KindGenerator is a generator.
	KindGenerator
	// KindNamespace is a module namespace.
	KindNamespace
	// KindHostFn is a host function.
	KindHostFn
	// KindBigIntObj is a BigInt wrapper object.
	KindBigIntObj
)

// PromiseState identifies the state of a JS Promise.
type PromiseState uint8

const (
	// PromisePending has not settled.
	PromisePending PromiseState = iota
	// PromiseFulfilled settled with a value.
	PromiseFulfilled
	// PromiseRejected settled with a reason.
	PromiseRejected
)

// DefaultHeapChunkSize is the default slab size for heap allocations.
const DefaultHeapChunkSize = 64

// FromBootHeap clones a BootImage's flattened object slice into an independent Heap.
func FromBootHeap(objs []Obj, weak bool) Heap {
	cloned := make([]Obj, len(objs))
	for i := range objs {
		cloned[i] = objs[i].Clone()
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
