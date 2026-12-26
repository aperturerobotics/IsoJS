package host

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ID identifies an object in a VM heap.
type ID uint32

// NoID marks an absent object reference, such as a null prototype.
const NoID ID = math.MaxUint32

// Atom identifies an interned property key: a well-known symbol when it is at
// most SymLast, otherwise an interned string.
type Atom uint32

// StrID identifies a string buffer in a Strings table.
type StrID uint32

// NoAtom is the atom that names nothing, used for anonymous functions.
const NoAtom Atom = 0

// SymLast is the highest atom reserved for symbols; string atoms follow it.
const SymLast Atom = 64

// Well-known symbol atoms.
const (
	// SymIterator is Symbol.iterator.
	SymIterator Atom = iota + 1
	// SymAsyncIterator is Symbol.asyncIterator.
	SymAsyncIterator
	// SymHasInstance is Symbol.hasInstance.
	SymHasInstance
	// SymToPrimitive is Symbol.toPrimitive.
	SymToPrimitive
	// SymToStringTag is Symbol.toStringTag.
	SymToStringTag
	// SymSpecies is Symbol.species.
	SymSpecies
	// SymIsConcatSpreadable is Symbol.isConcatSpreadable.
	SymIsConcatSpreadable
	// SymUnscopables is Symbol.unscopables.
	SymUnscopables
	// SymMatch is Symbol.match.
	SymMatch
	// SymMatchAll is Symbol.matchAll.
	SymMatchAll
	// SymReplace is Symbol.replace.
	SymReplace
	// SymSearch is Symbol.search.
	SymSearch
	// SymSplit is Symbol.split.
	SymSplit
)

// wellKnownSymbols holds the descriptions of the well-known symbol atoms.
var wellKnownSymbols = map[Atom]string{
	SymIterator:           "Symbol.iterator",
	SymAsyncIterator:      "Symbol.asyncIterator",
	SymHasInstance:        "Symbol.hasInstance",
	SymToPrimitive:        "Symbol.toPrimitive",
	SymToStringTag:        "Symbol.toStringTag",
	SymSpecies:            "Symbol.species",
	SymIsConcatSpreadable: "Symbol.isConcatSpreadable",
	SymUnscopables:        "Symbol.unscopables",
	SymMatch:              "Symbol.match",
	SymMatchAll:           "Symbol.matchAll",
	SymReplace:            "Symbol.replace",
	SymSearch:             "Symbol.search",
	SymSplit:              "Symbol.split",
}

// ---------------------------------------------------------------------------
// Values

// ValueKind discriminates the runtime representation of a Value.
type ValueKind uint8

// Value kinds.
const (
	// ValUndef is undefined.
	ValUndef ValueKind = iota
	// ValNull is null.
	ValNull
	// ValBool is a boolean held in Bool.
	ValBool
	// ValNum is a number held in Num.
	ValNum
	// ValStr is a string; Ref is its index.
	ValStr
	// ValObj is an object; Ref is its heap index.
	ValObj
	// ValSym is a symbol; Ref is its atom.
	ValSym
	// ValBig is a BigInt; Ref is its index.
	ValBig
	// ValUninit is the uninitialized marker for temporal dead zone bindings and array holes.
	ValUninit
)

// String returns the kind's name.
func (k ValueKind) String() string {
	switch k {
	case ValUndef:
		return "undefined"
	case ValNull:
		return "null"
	case ValBool:
		return "boolean"
	case ValNum:
		return "number"
	case ValStr:
		return "string"
	case ValObj:
		return "object"
	case ValSym:
		return "symbol"
	case ValBig:
		return "bigint"
	case ValUninit:
		return "uninitialized"
	default:
		return "unknown"
	}
}

// Value is a tagged runtime value. Ref holds the string, object, symbol or
// BigInt index for the reference kinds.
type Value struct {
	// Kind selects which field holds the payload.
	Kind ValueKind
	// Bool is the payload of a ValBool.
	Bool bool
	// Num is the payload of a ValNum.
	Num float64
	// Ref is the index payload of strings, objects, symbols and BigInts.
	Ref uint32
}

// UndefValue returns undefined.
func UndefValue() Value { return Value{Kind: ValUndef} }

// NullValue returns null.
func NullValue() Value { return Value{Kind: ValNull} }

// BoolValue returns a boolean.
func BoolValue(b bool) Value { return Value{Kind: ValBool, Bool: b} }

// NumValue returns a number.
func NumValue(n float64) Value { return Value{Kind: ValNum, Num: n} }

// StrValue returns a reference to a string buffer.
func StrValue(id StrID) Value { return Value{Kind: ValStr, Ref: uint32(id)} }

// ObjValue returns a reference to a heap object.
func ObjValue(id ID) Value { return Value{Kind: ValObj, Ref: uint32(id)} }

// SymValue returns a symbol.
func SymValue(a Atom) Value { return Value{Kind: ValSym, Ref: uint32(a)} }

// BigValue returns a reference to an entry of the VM's BigInt table.
func BigValue(index uint32) Value { return Value{Kind: ValBig, Ref: index} }

// UninitValue returns the sentinel of a binding in its temporal dead zone.
func UninitValue() Value { return Value{Kind: ValUninit} }

// AsObj returns the object the value references.
func (v Value) AsObj() (ID, bool) {
	if v.Kind != ValObj {
		return NoID, false
	}
	return ID(v.Ref), true
}

// AsStr returns the string buffer the value references.
func (v Value) AsStr() (StrID, bool) {
	if v.Kind != ValStr {
		return 0, false
	}
	return StrID(v.Ref), true
}

// AsNum returns the value's number.
func (v Value) AsNum() (float64, bool) {
	if v.Kind != ValNum {
		return 0, false
	}
	return v.Num, true
}

// IsNullish reports whether the value is undefined or null.
func (v Value) IsNullish() bool { return v.Kind == ValUndef || v.Kind == ValNull }

// IsTruthy reports the value's boolean conversion. Strings need their table to
// tell the empty string apart; BigInts need their table to tell zero apart.
// Either table may be nil, in which case those references count as truthy.
func (v Value) IsTruthy(strs *Strings, bigs []BigNum) bool {
	switch v.Kind {
	case ValBool:
		return v.Bool
	case ValNum:
		return v.Num != 0 && !math.IsNaN(v.Num)
	case ValStr:
		return strs == nil || strs.ByteLen(StrID(v.Ref)) > 0
	case ValBig:
		if int(v.Ref) < len(bigs) && bigs[v.Ref].Int != nil {
			return bigs[v.Ref].Int.Sign() != 0
		}
		return true
	case ValObj, ValSym:
		return true
	default:
		return false
	}
}

// ---------------------------------------------------------------------------
// Strings

// FreshStrings returns an empty table whose atoms start after the reserved
// symbol range. Buffer 0 is always the empty string.
func FreshStrings() *Strings {
	return &Strings{
		bufs:    []string{""},
		atomIdx: make(map[string]Atom),
	}
}

// setMark sets marks[i], growing marks as needed.
func setMark(marks []bool, i int) []bool {
	for len(marks) <= i {
		marks = append(marks, false)
	}
	marks[i] = true
	return marks
}

// Lone surrogates are stored as their 3-byte generalized UTF-8 encoding:
// 0xED followed by a byte in this range and one continuation byte.
const (
	surrogateLead   = 0xED
	surrogateSecond = 0xA0
	surrogateBytes  = 3
	bmpLimit        = 0x10000
)

// UTF16Len returns the length of text in UTF-16 code units. A lone surrogate
// in generalized UTF-8 counts as one unit and any other invalid byte as one.
func UTF16Len(text string) uint64 {
	// Step over leading ASCII, a unit a byte, eight bytes at a time.
	i := 0
	for i+8 <= len(text) && text[i]|text[i+1]|text[i+2]|text[i+3]|text[i+4]|text[i+5]|text[i+6]|text[i+7] < utf8.RuneSelf {
		i += 8
	}

	// Count the rest character by character.
	n := uint64(i)
	for i < len(text) {
		if text[i] < utf8.RuneSelf {
			n++
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(text[i:])
		switch {
		case r == utf8.RuneError && size <= 1 && i+surrogateBytes <= len(text) &&
			text[i] == surrogateLead && text[i+1] >= surrogateSecond:
			n++
			size = surrogateBytes
		case r >= bmpLimit:
			n += 2
		default:
			n++
		}
		i += max(size, 1)
	}
	return n
}

// ---------------------------------------------------------------------------
// Properties

// PropFlags are a property's attributes.
type PropFlags uint8

// Property attribute flags.
const (
	// PropWritable lets the value be assigned.
	PropWritable PropFlags = 1 << iota
	// PropEnumerable lists the property in enumeration.
	PropEnumerable
	// PropConfigurable lets the property be deleted or redefined.
	PropConfigurable
	// PropAccessor marks a getter/setter pair held in PropEntry.Accessor.
	PropAccessor
	// PropPendingStack marks an error's stack property that is computed on first read.
	PropPendingStack
	// PropDefault is the attribute set of a property made by plain assignment.
	PropDefault = PropWritable | PropEnumerable | PropConfigurable
	// PropHidden is the attribute set of a built-in's non-enumerable data property.
	PropHidden = PropWritable | PropConfigurable
)

// Has reports whether every flag in mask is set.
func (f PropFlags) Has(mask PropFlags) bool { return f&mask == mask }

// ---------------------------------------------------------------------------
// Objects

// ObjKind discriminates the internal payload of a heap object.
type ObjKind uint8

// Object kinds.
const (
	// KindOrdinary is an ordinary object.
	KindOrdinary ObjKind = iota
	// KindArray is an array.
	KindArray
	// KindFunction is a compiled function.
	KindFunction
	// KindNative is a native function.
	KindNative
	// KindBound is a bound function.
	KindBound
	// KindPromise is a promise.
	KindPromise
	// KindMap is a Map.
	KindMap
	// KindSet is a Set.
	KindSet
	// KindWeakMap is a WeakMap.
	KindWeakMap
	// KindWeakSet is a WeakSet.
	KindWeakSet
	// KindArrayBuffer is an ArrayBuffer.
	KindArrayBuffer
	// KindTypedArray is a typed array.
	KindTypedArray
	// KindDataView is a DataView.
	KindDataView
	// KindError is an error object.
	KindError
	// KindProxy is a Proxy.
	KindProxy
	// KindNamespace is a module namespace.
	KindNamespace
	// KindGenerator is a generator.
	KindGenerator
	// KindRegExp is a regular expression.
	KindRegExp
	// KindDate is a Date.
	KindDate
	// KindBoxed is a boxed primitive.
	KindBoxed
)

// IsCallable reports whether objects of this kind can be called.
func (k ObjKind) IsCallable() bool {
	return k == KindFunction || k == KindNative || k == KindBound
}

// TypedElem is the element type of a typed array.
type TypedElem uint8

// Typed array element types.
const (
	// ElemInt8 is Int8Array.
	ElemInt8 TypedElem = iota
	// ElemUint8 is Uint8Array.
	ElemUint8
	// ElemUint8Clamped is Uint8ClampedArray.
	ElemUint8Clamped
	// ElemInt16 is Int16Array.
	ElemInt16
	// ElemUint16 is Uint16Array.
	ElemUint16
	// ElemInt32 is Int32Array.
	ElemInt32
	// ElemUint32 is Uint32Array.
	ElemUint32
	// ElemFloat32 is Float32Array.
	ElemFloat32
	// ElemFloat64 is Float64Array.
	ElemFloat64
	// ElemBigInt64 is BigInt64Array.
	ElemBigInt64
	// ElemBigUint64 is BigUint64Array.
	ElemBigUint64
)

// Size returns the element's width in bytes.
func (e TypedElem) Size() int {
	switch e {
	case ElemInt8, ElemUint8, ElemUint8Clamped:
		return 1
	case ElemInt16, ElemUint16:
		return 2
	case ElemInt32, ElemUint32, ElemFloat32:
		return 4
	default:
		return 8
	}
}

// NativeFunc implements a built-in function. A thrown JS value is returned as
// a *Thrown error.
type NativeFunc func(vm *VM, this Value, args []Value) (Value, error)

// PromiseState is the settlement state of a promise.
type PromiseState uint8

// Promise states.
const (
	// PromisePending has not settled.
	PromisePending PromiseState = iota
	// PromiseFulfilled settled with a value.
	PromiseFulfilled
	// PromiseRejected settled with a reason.
	PromiseRejected
)

// String returns the state's name.
func (s PromiseState) String() string {
	switch s {
	case PromiseFulfilled:
		return "fulfilled"
	case PromiseRejected:
		return "rejected"
	default:
		return "pending"
	}
}

// ReactionKind discriminates what a promise reaction does when it runs.
type ReactionKind uint8

// Reaction kinds.
const (
	// ReactionThen calls OnFulfilled or OnRejected and settles Derived with the result.
	ReactionThen ReactionKind = iota
	// ReactionAwait resumes the suspended coroutine Coroutine.
	ReactionAwait
	// ReactionCallback calls the Go callback Callback.
	ReactionCallback
)

// ---------------------------------------------------------------------------
// Frames and coroutines

// FrameKind discriminates what a call frame runs.
type FrameKind uint8

// Frame kinds.
const (
	// FrameCode runs bytecode.
	FrameCode FrameKind = iota
	// FrameNative runs a built-in function.
	FrameNative
	// FrameHost runs a host function.
	FrameHost
	// FrameAsync runs the bytecode of the async coroutine Frame.Coroutine.
	FrameAsync
)

// ---------------------------------------------------------------------------
// Limits and diagnostics

// Clock selects the time source run limits are measured with.
type Clock uint8

// Clocks.
const (
	// ClockWall measures elapsed wall clock time.
	ClockWall Clock = iota
	// ClockThreadCPU measures CPU time consumed by the executing thread.
	ClockThreadCPU
)

// Default limit values.
const (
	// DefaultTimeoutMS is the default execution timeout in milliseconds.
	DefaultTimeoutMS uint64 = 10_000
	// DefaultMaxOutputBytes is the default console output bound.
	DefaultMaxOutputBytes uint64 = 1 << 20
	// DefaultMaxHeapBytes is the default heap bound.
	DefaultMaxHeapBytes uint64 = 256 << 20
	// DefaultMaxValueDepth is the default depth bound for values crossing the host boundary.
	DefaultMaxValueDepth uint64 = 1024
)

// DefaultLimits returns the limits a run gets unless configured otherwise.
func DefaultLimits() Limits {
	return Limits{
		TimeoutMS:      DefaultTimeoutMS,
		MaxOutputBytes: DefaultMaxOutputBytes,
		MaxHeapBytes:   DefaultMaxHeapBytes,
		Clock:          ClockWall,
		MaxValueDepth:  DefaultMaxValueDepth,
	}
}

// DiagnosticKind classifies a failed run.
type DiagnosticKind uint8

// Diagnostic kinds.
const (
	// DiagSyntaxError is a parse error.
	DiagSyntaxError DiagnosticKind = iota
	// DiagTypeError is a TypeError.
	DiagTypeError
	// DiagReferenceError is a ReferenceError.
	DiagReferenceError
	// DiagRangeError is a RangeError.
	DiagRangeError
	// DiagUncaught is any other uncaught exception.
	DiagUncaught
	// DiagTimeout is a run that exceeded its time limit.
	DiagTimeout
	// DiagOutputLimit is a run that exceeded its output limit.
	DiagOutputLimit
	// DiagHeapLimit is a run that exceeded its heap limit.
	DiagHeapLimit
	// DiagStepLimit is a run that exceeded its step limit.
	DiagStepLimit
	// DiagHostError is a failure a host function reported.
	DiagHostError
	// DiagInternal is a failure inside the VM.
	DiagInternal
	// DiagInterrupted is a run a host call or the host interrupted.
	DiagInterrupted
)

// String returns the kind's name.
func (k DiagnosticKind) String() string {
	switch k {
	case DiagSyntaxError:
		return "SyntaxError"
	case DiagTypeError:
		return "TypeError"
	case DiagReferenceError:
		return "ReferenceError"
	case DiagRangeError:
		return "RangeError"
	case DiagUncaught:
		return "Error"
	case DiagTimeout:
		return "Timeout"
	case DiagOutputLimit:
		return "OutputLimit"
	case DiagHeapLimit:
		return "HeapLimit"
	case DiagStepLimit:
		return "StepLimit"
	case DiagHostError:
		return "HostError"
	case DiagInterrupted:
		return "Interrupted"
	default:
		return "InternalError"
	}
}

// ---------------------------------------------------------------------------
// Host values

// HostValueKind discriminates a HostValue.
type HostValueKind uint8

// Host value kinds.
const (
	// HostUndefined is undefined.
	HostUndefined HostValueKind = iota
	// HostNull is null.
	HostNull
	// HostBool is a boolean.
	HostBool
	// HostNumber is a number.
	HostNumber
	// HostText is a string.
	HostText
	// HostBigInt is a BigInt.
	HostBigInt
	// HostArray is an array of Items.
	HostArray
	// HostObject is an object of Entries.
	HostObject
	// HostBytes is a byte string.
	HostBytes
	// HostError is an error.
	HostError
	// HostMap and HostSet are a Map's entries (Pairs) and a Set's items (Items).
	HostMap
	// HostSet is a Set's items (Items).
	HostSet
	// HostFunc is a host function (Func) the program may call.
	HostFunc
	// HostDurable is a durable host function (Durable) whose calls survive a suspend.
	HostDurable
	// HostNamespace is a host namespace (Namespace) whose functions are found by path.
	HostNamespace
	// HostLocated is an error, as HostError, that a host function throws to be
	// located at its call.
	HostLocated
	// HostInterrupt is thrown by a host function to interrupt the whole run.
	HostInterrupt
	// HostHole is an array hole.
	HostHole
)

// HostThrow returns a result that throws v.
func HostThrow(v HostValue) HostResult { return HostResult{Thrown: &v} }

// HostOK returns a successful result.
func HostOK(v HostValue) HostResult { return HostResult{Value: v} }

// HostErr returns a failed result.
func HostErr(kind DiagnosticKind, message string) HostResult {
	return HostResult{Err: &Diagnostic{Kind: kind, Message: message}}
}

// ---------------------------------------------------------------------------
// The VM

// nativeErrorNames lists the error constructors the realm makes prototypes for.
var nativeErrorNames = []string{"TypeError", "RangeError", "SyntaxError", "ReferenceError", "EvalError", "URIError"}

// Formatting bounds for FormatValue.
const (
	formatMaxDepth = 2
	formatMaxItems = 100
)

// DefaultFileName names the main program in stack lines.
const DefaultFileName = "main.js"

// maxBoundDepth bounds how many bind layers Call unwraps.
const maxBoundDepth = 10_000

// argAt returns args[i], or undefined past the end.
func argAt(args []Value, i int) Value {
	if i < len(args) {
		return args[i]
	}
	return UndefValue()
}

// ignoreThrown drops a JS exception, keeping any other failure.
func ignoreThrown(err error) error {
	var thrown *Thrown
	if errors.As(err, &thrown) {
		return nil
	}
	return err
}

// Number formatting thresholds of Number.prototype.toString.
const (
	maxPlainNumber = 1e21
	minPlainNumber = 1e-6
)

// FormatNumber renders n as JavaScript's Number.prototype.toString does.
func FormatNumber(n float64) string {
	// Format the special values NaN and the infinities first.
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
	abs := math.Abs(n)
	if abs >= minPlainNumber && abs < maxPlainNumber {
		// A whole number float64 holds exactly prints as an integer.
		if whole := int64(n); abs < 1<<53 && float64(whole) == n {
			return strconv.FormatInt(whole, 10)
		}
		return strconv.FormatFloat(n, 'f', -1, 64)
	}

	// Exponent form: Go writes "1e+21" and "1e-07"; JS drops the exponent's leading zeros.
	s := strconv.FormatFloat(n, 'e', -1, 64)
	mant, exp, _ := strings.Cut(s, "e")
	sign := exp[:1]
	exp = strings.TrimLeft(exp[1:], "0")
	return mant + "e" + sign + exp
}
