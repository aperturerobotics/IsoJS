// Package vm implements the Isojs stack virtual machine: frames, calls,
// exceptions, generators, coroutines, suspension, and the microtask driver.
package vm

import (
	"math"
)

// Id identifies a heap-allocated object in the VM.
type Id uint32

// NoID is a sentinel Id indicating the absence of an object reference.
const NoID Id = math.MaxUint32

// Atom identifies an interned string in the VM's string table.
type Atom uint32

// StrID identifies a string buffer in the VM's string table.
type StrID uint32

// DiagnosticKind classifies interpreter and runtime diagnostics.
type DiagnosticKind uint8

const (
	DiagnosticExecutionFailure DiagnosticKind = iota
	DiagnosticInvalidDataValue
	DiagnosticUnsupportedSyntax
	DiagnosticTimeoutExceeded
	DiagnosticSliceExceeded
	DiagnosticStepExceeded
)

// Clock selects the time source used for execution timeouts.
type Clock uint8

const (
	ClockWall Clock = iota
	ClockThreadCPU
)

// Limits configures execution bounds for a VM run.
type Limits struct {
	TimeoutMS      *uint64
	SliceMS        *uint64
	MaxHeapBytes   *uint64
	MaxSteps       *uint64
	MaxOutputBytes *uint64
	Clock          Clock
	Seed           uint64
}

// ValueKind discriminates the runtime type of a Value.
type ValueKind uint8

const (
	KindUndef ValueKind = iota
	KindNull
	KindBool
	KindNum
	KindStr
	KindObj
	KindBig
	KindSym
	KindUninit
)

// UndefValue returns the undefined value.
func UndefValue() Value { return Value{Kind: KindUndef} }

// NullValue returns the null value.
func NullValue() Value { return Value{Kind: KindNull} }

// UninitValue returns the uninitialized temporal-dead-zone sentinel value.
func UninitValue() Value { return Value{Kind: KindUninit} }

// BoolValue constructs a boolean Value.
func BoolValue(b bool) Value { return Value{Kind: KindBool, Bool: b} }

// NumValue constructs a numeric Value.
func NumValue(n float64) Value { return Value{Kind: KindNum, Num: n} }

// StrValue constructs a string Value referencing a StrID.
func StrValue(s StrID) Value { return Value{Kind: KindStr, Str: s} }

// ObjValue constructs an object Value referencing a heap Id.
func ObjValue(id Id) Value { return Value{Kind: KindObj, Obj: id} }

// BigValue constructs a BigInt Value referencing an interned BigInt heap Id.
func BigValue(id Id) Value { return Value{Kind: KindBig, Obj: id} }

// SymValue constructs a Symbol Value.
func SymValue(s uint32) Value { return Value{Kind: KindSym, Sym: s} }

// Slot is a stack/cell storage slot holding a Value.
type Slot = Value

// Ok constructs a successful Res carrying v.
func Ok(v Value) Res { return Res{Value: v} }

// ErrRes constructs an error Res carrying the thrown value e.
func ErrRes(e Value) Res { return Res{Err: e, IsErr: true} }

// PropFlags describes property descriptor attributes.
type PropFlags uint8

const (
	PropWritable     PropFlags = 1 << 0
	PropEnumerable   PropFlags = 1 << 1
	PropConfigurable PropFlags = 1 << 2
	PropDefault      PropFlags = PropWritable | PropEnumerable | PropConfigurable
	PropHidden       PropFlags = PropWritable | PropConfigurable
)

// ObjKind discriminates the internal storage of a heap Obj.
type ObjKind uint8

const (
	ObjOrdinary ObjKind = iota
	ObjArray
	ObjClosure
	ObjNative
	ObjBound
	ObjError
	ObjGenerator
	ObjAsyncGenerator
	ObjPromise
	ObjBigInt
	ObjNamespace
	ObjTemplate

	// Kinds whose payloads are managed by the host built-in packages.

	// ObjMap is a Map instance; Table holds its entries.
	ObjMap
	// ObjSet is a Set instance; Table holds its values as keys.
	ObjSet
	// ObjMapIter is a Map or Set iterator; MapIter holds its cursor.
	ObjMapIter
	// ObjBytes is an ArrayBuffer, DataView, or typed array; Bytes describes the view.
	ObjBytes
	// ObjStorage is the raw byte store shared by ArrayBuffer views; Storage holds the bytes.
	ObjStorage
	// ObjDecoder is a TextDecoder instance; Decoder holds its options.
	ObjDecoder
	// ObjExoticIter is a live iterator over an array or byte view; Exotic holds its cursor.
	ObjExoticIter
	// ObjIterHelper is an iterator helper object; Data holds the host helper state.
	ObjIterHelper
	// ObjDate is a Date instance; Data holds its *DateData.
	ObjDate
	// ObjAsyncFromSync adapts a sync iterator for a for await or an async
	// yield*; Data holds its *asyncFromSync.
	ObjAsyncFromSync
	// ObjArguments is a function's arguments object: an ordinary object with
	// index keys, a hidden length and a hidden Symbol.iterator.
	ObjArguments
	// ObjHost is a host built-in object whose state is its Data payload, such
	// as a URL or Headers; see host-object.go.
	ObjHost
	// ObjWeakMap is a WeakMap instance; Table holds its entries.
	ObjWeakMap
	// ObjWeakSet is a WeakSet instance; Table holds its values as keys.
	ObjWeakSet
)

// ObjPlain is an alias of ObjOrdinary used by host code for plain objects.
const ObjPlain = ObjOrdinary

// GenStatus represents the lifecycle state of a generator.
type GenStatus uint8

const (
	GenSuspended GenStatus = iota
	GenRunning
	GenDone
)

// PromiseStatus represents whether a promise is pending, fulfilled, or rejected.
type PromiseStatus uint8

const (
	PromisePending PromiseStatus = iota
	PromiseFulfilled
	PromiseRejected
)
