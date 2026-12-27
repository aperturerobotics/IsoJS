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
	// DiagnosticExecutionFailure is the generic failure kind for errors raised
	// while running the program.
	DiagnosticExecutionFailure DiagnosticKind = iota
	// DiagnosticInvalidDataValue is the kind for values that cannot cross the host
	// boundary, such as circular values.
	DiagnosticInvalidDataValue
	// DiagnosticUnsupportedSyntax is the kind for syntax that compiled to an
	// unsupported-feature throw.
	DiagnosticUnsupportedSyntax
	// DiagnosticTimeoutExceeded is the kind for a run that passed
	// Limits.TimeoutMS.
	DiagnosticTimeoutExceeded
	// DiagnosticSliceExceeded is the kind for a stretch that ran past
	// Limits.SliceMS without awaiting.
	DiagnosticSliceExceeded
	// DiagnosticStepExceeded is the kind for a run that passed Limits.MaxSteps.
	DiagnosticStepExceeded
	// DiagnosticObjectLimitExceeded is the kind for a run that reached
	// Limits.MaxObjects live heap objects.
	DiagnosticObjectLimitExceeded
	// DiagnosticStringLimitExceeded is the kind for a run that reached
	// Limits.MaxStrings live strings.
	DiagnosticStringLimitExceeded
	// DiagnosticHost is the kind of a failure a host function threw with a
	// kind of its own, which Failure.Name holds.
	DiagnosticHost
	// DiagnosticMemoryLimitExceeded is the kind for a run whose heap passed
	// Limits.MaxHeapBytes.
	DiagnosticMemoryLimitExceeded
)

// Clock selects the time source used for execution timeouts.
type Clock uint8

const (
	// ClockWall is the wall clock time source.
	ClockWall Clock = iota
	// ClockThreadCPU is the thread CPU time source.
	ClockThreadCPU
)

// Limits configures execution bounds for a VM run.
type Limits struct {
	// TimeoutMS is the total execution timeout in milliseconds, or nil for none.
	TimeoutMS *uint64
	// SliceMS is the longest stretch in milliseconds between awaits, or nil for
	// none.
	SliceMS *uint64
	// MaxHeapBytes is the heap size cap in bytes, or nil for none.
	MaxHeapBytes *uint64
	// MaxSteps is the step cap, or nil for none.
	MaxSteps *uint64
	// MaxOutputBytes is the cap in bytes on console output, or nil for none.
	MaxOutputBytes *uint64
	// MaxObjects is the most objects the run may hold live, freed slots
	// reused first; nil is DefaultMaxObjects. Reaching it stops the run with
	// DiagnosticObjectLimitExceeded. Values are held to 1 through LimitCeiling.
	MaxObjects *uint64
	// MaxStrings is the most strings the run may hold live; nil is
	// DefaultMaxStrings. Reaching it stops the run with
	// DiagnosticStringLimitExceeded. Values are held to 1 through LimitCeiling.
	MaxStrings *uint64
	// MaxArrayLength is the longest array a built-in or an index may make or
	// grow, and (times 8 bytes) the largest ArrayBuffer; nil is
	// DefaultMaxArrayLength. Going past it throws a RangeError the program may
	// catch. Values are held to 1 through LimitCeiling.
	MaxArrayLength *uint64
	// Clock is the time source used for the timeout.
	Clock Clock
	// Seed is a seed value carried with the limits. The VM itself seeds its random source from the clock.
	Seed uint64
	// Collect enables collection during execution at interpreter safe points
	// inside HostSafe. Persistent engine sessions also collect between runs.
	Collect bool
	// AllowCircular disables the acyclic data-graph check on object and array
	// writes (vm/circular.go) for workloads such as AST binders that store
	// parent back-references. Defaults to false.
	AllowCircular bool
	// AllowFunctionConstructors permits constructing non-arrow regular functions
	// with `new fn(...)` (standard ES5 [[Construct]]), for bundles such as the
	// TypeScript compiler that construct plain functions. Defaults to false.
	AllowFunctionConstructors bool
}

// Default limit values for DefaultLimits.
const (
	// DefaultTimeoutMS is the default execution timeout in milliseconds.
	DefaultTimeoutMS uint64 = 10_000
	// DefaultMaxHeapBytes is the default heap size cap in bytes.
	DefaultMaxHeapBytes uint64 = 256 << 20
)

// DefaultLimits returns bounds for running untrusted or unattended code: the
// same timeout and heap cap host.DefaultLimits applies. The step cap and the
// slice bound stay unset, since the timeout already bounds a runaway loop, and
// MaxOutputBytes is left unset because the VM itself does not enforce it. The
// zero Limits remains "no limits"; callers opt in to these.
func DefaultLimits() Limits {
	timeout := DefaultTimeoutMS
	heap := DefaultMaxHeapBytes
	return Limits{
		TimeoutMS:    &timeout,
		MaxHeapBytes: &heap,
		Clock:        ClockWall,
	}
}

// ValueKind discriminates the runtime type of a Value.
type ValueKind uint8

const (
	// KindUndef is the undefined value.
	KindUndef ValueKind = iota
	// KindNull is the null value.
	KindNull
	// KindBool is a boolean, held in Value.Bool.
	KindBool
	// KindNum is a number, held in Value.Num.
	KindNum
	// KindStr is a string, held in Value.Str.
	KindStr
	// KindObj is an object, held in Value.Obj.
	KindObj
	// KindBig is a BigInt, held in Value.Obj.
	KindBig
	// KindSym is a symbol, held in Value.Sym.
	KindSym
	// KindUninit is the uninitialized temporal dead zone marker.
	KindUninit
	// kindCell names a closure cell by its index in Vm.Cells, held in
	// Value.ref. Only a frame's local slot for a captured variable holds
	// one, where the collector's mark finds it; no program sees it.
	kindCell
	// kindBinding names, in the same way, the closure cell of a variable that
	// OpBindGlobal made a global, and holds its BindingKind in Value.Num. Only
	// Vm.Globals and Vm.GlobalMap hold one, for readGlobal and LookupGlobal to
	// read through.
	kindBinding
)

// cellValue constructs the local slot Value that names closure cell idx.
func cellValue(idx uint32) Value { return Value{Kind: kindCell, ref: idx} }

// bindingValue constructs the global Value that names closure cell idx.
func bindingValue(idx uint32, kind BindingKind) Value {
	return Value{Kind: kindBinding, ref: idx, Num: float64(kind)}
}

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
func StrValue(s StrID) Value { return Value{Kind: KindStr, ref: uint32(s)} }

// ObjValue constructs an object Value referencing a heap Id.
func ObjValue(id Id) Value { return Value{Kind: KindObj, ref: uint32(id)} }

// BigValue constructs a BigInt Value referencing an interned BigInt heap Id.
func BigValue(id Id) Value { return Value{Kind: KindBig, ref: uint32(id)} }

// SymValue constructs a Symbol Value.
func SymValue(s uint32) Value { return Value{Kind: KindSym, ref: s} }

// Slot is a stack/cell storage slot holding a Value.
type Slot = Value

// Ok constructs a successful Res carrying v.
func Ok(v Value) Res { return Res{Value: v} }

// ErrRes constructs an error Res carrying the thrown value e.
func ErrRes(e Value) Res { return Res{Err: e, IsErr: true} }

// PropFlags describes property descriptor attributes.
type PropFlags uint8

const (
	// PropWritable marks a property whose value can be assigned.
	PropWritable PropFlags = 1 << 0
	// PropEnumerable marks a property that shows up in key enumeration.
	PropEnumerable PropFlags = 1 << 1
	// PropConfigurable marks a property that can be deleted or redefined.
	PropConfigurable PropFlags = 1 << 2
	// PropDefault is the flag set of a plain assigned property, with all three
	// attributes.
	PropDefault PropFlags = PropWritable | PropEnumerable | PropConfigurable
	// PropHidden is writable and configurable but not enumerable.
	PropHidden PropFlags = PropWritable | PropConfigurable
	// PropPendingStack marks an error's stack whose value holds only its
	// lines until the first read formats its header (see stack.go). It is
	// not an attribute: descriptors never report it, and any write or
	// definition of the property drops it.
	PropPendingStack PropFlags = 1 << 3
)

// ObjKind discriminates the internal storage of a heap Obj.
type ObjKind uint8

const (
	// ObjOrdinary is a plain object.
	ObjOrdinary ObjKind = iota
	// ObjArray is an array.
	ObjArray
	// ObjClosure is a function with a bytecode body.
	ObjClosure
	// ObjNative is a function implemented by the host.
	ObjNative
	// ObjBound is a function bound to a this value and leading arguments.
	ObjBound
	// ObjError is an error object.
	ObjError
	// ObjGenerator is a generator instance.
	ObjGenerator
	// ObjAsyncGenerator is an async generator instance.
	ObjAsyncGenerator
	// ObjPromise is a promise.
	ObjPromise
	// ObjBigInt is an interned BigInt value.
	ObjBigInt
	// ObjNamespace is a module namespace object.
	ObjNamespace
	// ObjTemplate is the object kind reserved for tagged template strings objects.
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
	// ObjProxy is an ES6 Proxy object; Payload holds its *ProxyData.
	ObjProxy
	// ObjWrapper is the wrapper object of a primitive; Items holds the
	// primitive. See wrapper.go.
	ObjWrapper
	// ObjWeakRef is a WeakRef instance; WeakRef holds its target.
	ObjWeakRef
	// ObjFinalization is a FinalizationRegistry instance; Finalization holds
	// its registrations.
	ObjFinalization
)

// ObjPlain is an alias of ObjOrdinary used by host code for plain objects.
const ObjPlain = ObjOrdinary

// GenStatus represents the lifecycle state of a generator.
type GenStatus uint8

const (
	// GenSuspended is a generator that has not started or is stopped at a yield.
	GenSuspended GenStatus = iota
	// GenRunning is a generator that is executing.
	GenRunning
	// GenDone is a generator that has finished.
	GenDone
)

// PromiseStatus represents whether a promise is pending, fulfilled, or rejected.
type PromiseStatus uint8

const (
	// PromisePending is a promise that is not settled yet.
	PromisePending PromiseStatus = iota
	// PromiseFulfilled is a promise settled with a value.
	PromiseFulfilled
	// PromiseRejected is a promise settled with a reason.
	PromiseRejected
)
