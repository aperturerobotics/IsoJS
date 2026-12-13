package host

import (
	"errors"
	"fmt"
	"math"
	"math/big"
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
	SymIterator Atom = iota + 1
	SymAsyncIterator
	SymHasInstance
	SymToPrimitive
	SymToStringTag
	SymSpecies
	SymIsConcatSpreadable
	SymUnscopables
	SymMatch
	SymMatchAll
	SymReplace
	SymSearch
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
	Kind ValueKind
	Bool bool
	Num  float64
	Ref  uint32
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

// Strings is the string and atom table: string buffers addressed by StrID and
// interned property-key atoms addressed by Atom.
type Strings struct {
	bufs    []string
	atoms   []string
	atomIdx map[string]Atom
	// builtinBufs and builtinAtoms mark the strings and atoms the runtime made
	// for itself, which the heap measurement does not count.
	builtinBufs  []bool
	builtinAtoms []bool
}

// FreshStrings returns an empty table whose atoms start after the reserved
// symbol range. Buffer 0 is always the empty string.
func FreshStrings() *Strings {
	return &Strings{
		bufs:    []string{""},
		atomIdx: make(map[string]Atom),
	}
}

// Intern returns the atom for s, interning it on first use.
func (s *Strings) Intern(text string) Atom {
	if a, ok := s.atomIdx[text]; ok {
		return a
	}
	a := SymLast + 1 + Atom(len(s.atoms))
	s.atoms = append(s.atoms, text)
	s.atomIdx[text] = a
	return a
}

// Lookup returns the atom for text when it is already interned.
func (s *Strings) Lookup(text string) (Atom, bool) {
	a, ok := s.atomIdx[text]
	return a, ok
}

// Alloc stores a new string buffer and returns its id.
func (s *Strings) Alloc(text string) StrID {
	if text == "" {
		return 0
	}
	s.bufs = append(s.bufs, text)
	return StrID(len(s.bufs) - 1)
}

// Get returns the text of a string buffer, or "" for an unknown id.
func (s *Strings) Get(id StrID) string {
	if int(id) >= len(s.bufs) {
		return ""
	}
	return s.bufs[id]
}

// AtomStr returns the text an atom names: the string for a string atom, the
// description for a well-known symbol, or "" otherwise.
func (s *Strings) AtomStr(a Atom) string {
	if a <= SymLast {
		return wellKnownSymbols[a]
	}
	idx := int(a - SymLast - 1)
	if idx >= len(s.atoms) {
		return ""
	}
	return s.atoms[idx]
}

// Len returns the number of string buffers.
func (s *Strings) Len() int { return len(s.bufs) }

// AtomCount returns the number of interned string atoms.
func (s *Strings) AtomCount() int { return len(s.atoms) }

// ByteLen returns the UTF-8 byte length of a string buffer.
func (s *Strings) ByteLen(id StrID) uint64 { return uint64(len(s.Get(id))) }

// UTF16Len returns the length of a string buffer in UTF-16 code units.
func (s *Strings) UTF16Len(id StrID) uint64 { return UTF16Len(s.Get(id)) }

// SetBuiltin marks a string buffer as the runtime's own.
func (s *Strings) SetBuiltin(id StrID) { s.builtinBufs = setMark(s.builtinBufs, int(id)) }

// IsBuiltin reports whether a string buffer is the runtime's own.
func (s *Strings) IsBuiltin(id StrID) bool { return int(id) < len(s.builtinBufs) && s.builtinBufs[id] }

// SetAtomBuiltin marks a string atom as the runtime's own.
func (s *Strings) SetAtomBuiltin(a Atom) {
	if a > SymLast {
		s.builtinAtoms = setMark(s.builtinAtoms, int(a-SymLast-1))
	}
}

// IsAtomBuiltin reports whether a string atom is the runtime's own.
func (s *Strings) IsAtomBuiltin(a Atom) bool {
	i := int64(a) - int64(SymLast) - 1
	return i >= 0 && i < int64(len(s.builtinAtoms)) && s.builtinAtoms[i]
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
	var n uint64
	for i := 0; i < len(text); {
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
	PropWritable PropFlags = 1 << iota
	PropEnumerable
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

// Accessor is the getter and setter of an accessor property; either may be
// undefined.
type Accessor struct {
	Get Value
	Set Value
}

// PropEntry is one own property of an object.
type PropEntry struct {
	Key      Atom
	Value    Value
	Flags    PropFlags
	Accessor *Accessor
}

// ---------------------------------------------------------------------------
// Objects

// ObjKind discriminates the internal payload of a heap object.
type ObjKind uint8

// Object kinds.
const (
	KindOrdinary ObjKind = iota
	KindArray
	KindFunction
	KindNative
	KindBound
	KindPromise
	KindMap
	KindSet
	KindWeakMap
	KindWeakSet
	KindArrayBuffer
	KindTypedArray
	KindDataView
	KindError
	KindProxy
	KindNamespace
	KindGenerator
	KindRegExp
	KindDate
	KindBoxed
)

// IsCallable reports whether objects of this kind can be called.
func (k ObjKind) IsCallable() bool {
	return k == KindFunction || k == KindNative || k == KindBound
}

// ArrayBuffer is the byte store behind ArrayBuffer, typed array and DataView objects.
type ArrayBuffer struct {
	Data     []byte
	Detached bool
	// MaxLen is the maximum length of a resizable buffer, or -1 for a fixed one.
	MaxLen int
}

// TypedElem is the element type of a typed array.
type TypedElem uint8

// Typed array element types.
const (
	ElemInt8 TypedElem = iota
	ElemUint8
	ElemUint8Clamped
	ElemInt16
	ElemUint16
	ElemInt32
	ElemUint32
	ElemFloat32
	ElemFloat64
	ElemBigInt64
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

// TypedArray is a view over an ArrayBuffer object, for typed arrays and DataViews.
type TypedArray struct {
	Buffer ID
	Elem   TypedElem
	Offset uint32
	// Length counts elements for a typed array and bytes for a DataView.
	Length uint32
	// Tracking marks a view whose length follows a resizable buffer.
	Tracking bool
}

// BigNum is one entry of the VM's BigInt table.
type BigNum struct {
	Int *big.Int
}

// String returns the decimal digits of the BigInt.
func (b BigNum) String() string {
	if b.Int == nil {
		return "0"
	}
	return b.Int.String()
}

// Closure is a bytecode function: its prototype and captured cells.
type Closure struct {
	Proto  *FuncProto
	Upvals []uint32
	// This is the captured receiver of an arrow function.
	This Value
	// Home is the object a method's super lookups start from.
	Home Value
	// Fields is a class constructor's instance-field initializer.
	Fields Value
}

// NativeFunc implements a built-in function. A thrown JS value is returned as
// a *Thrown error.
type NativeFunc func(vm *VM, this Value, args []Value) (Value, error)

// NativeFn is a built-in function object's payload.
type NativeFn struct {
	Name   string
	Length uint32
	Fn     NativeFunc
	// Data holds values the function closes over, kept reachable by the collector.
	Data []Value
	// Ctor marks a function that may be called with new.
	Ctor bool
}

// BoundFn is the payload of a function made by Function.prototype.bind.
type BoundFn struct {
	Target ID
	This   Value
	Args   []Value
}

// PromiseState is the settlement state of a promise.
type PromiseState uint8

// Promise states.
const (
	PromisePending PromiseState = iota
	PromiseFulfilled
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

// Reaction is a pending subscription to a promise's settlement.
type Reaction struct {
	Kind        ReactionKind
	OnFulfilled Value
	OnRejected  Value
	// Derived is the promise a Then reaction settles, or NoID.
	Derived   ID
	Coroutine uint32
	Callback  func(vm *VM, state PromiseState, v Value) error
}

// Promise is a promise object's payload.
type Promise struct {
	State     PromiseState
	Result    Value
	Reactions []Reaction
	// Handled records whether a rejection has ever had a handler.
	Handled bool
	// Thrown records where a rejection was thrown, when known.
	Thrown *Thrown
}

// ProxyData is a proxy object's payload.
type ProxyData struct {
	Target  ID
	Handler ID
	Revoked bool
}

// NamespaceData is a module namespace object's payload.
type NamespaceData struct {
	// Path names the module or host namespace, as in "fs.promises".
	Path string
	// Exports lists the namespace's export names in order.
	Exports []Atom
}

// MapEntry is one live entry of a Map, Set, WeakMap or WeakSet.
type MapEntry struct {
	Key   Value
	Value Value
}

// Obj is a heap object: its prototype, own properties and kind payload.
type Obj struct {
	Kind ObjKind
	// Proto is the prototype object, or NoID for null.
	Proto      ID
	Extensible bool
	Props      []PropEntry

	// Kind payloads; only those matching Kind are set.
	Elems     []Value
	Closure   *Closure
	Native    *NativeFn
	Bound     *BoundFn
	Promise   *Promise
	Entries   []MapEntry
	Buffer    *ArrayBuffer
	View      *TypedArray
	Proxy     *ProxyData
	Namespace *NamespaceData
	// Coroutine indexes VM.Coroutines for a generator.
	Coroutine uint32
	// Prim is a boxed primitive, or a Date's time value.
	Prim Value
	// Source and Flags are a RegExp's pattern and flags.
	Source string
	Flags  string
	// Failure is an error's record of where it failed, when it has one.
	Failure *ErrorInfo
}

// ErrorInfo records where an error object failed, for its stack.
type ErrorInfo struct {
	// Kind is the failure's diagnostic kind.
	Kind DiagnosticKind
	// Offset and Source locate the failure, when HasOffset.
	Offset    uint32
	HasOffset bool
	Source    uint32
	// Trace is the stack lines located for it, when HasTrace.
	Trace    string
	HasTrace bool
	// Host marks a failure a host function made.
	Host bool
}

// NewObj returns an empty extensible object of kind with prototype proto.
func NewObj(kind ObjKind, proto ID) Obj {
	return Obj{Kind: kind, Proto: proto, Extensible: true}
}

// Find returns the index of the own property key.
func (o *Obj) Find(key Atom) (int, bool) {
	for i := range o.Props {
		if o.Props[i].Key == key {
			return i, true
		}
	}
	return -1, false
}

// Own returns the own property key.
func (o *Obj) Own(key Atom) (PropEntry, bool) {
	if i, ok := o.Find(key); ok {
		return o.Props[i], true
	}
	return PropEntry{}, false
}

// Put defines or replaces the own data property key, keeping its position
// when it already exists.
func (o *Obj) Put(key Atom, v Value, flags PropFlags) {
	entry := PropEntry{Key: key, Value: v, Flags: flags &^ PropAccessor}
	if i, ok := o.Find(key); ok {
		o.Props[i] = entry
		return
	}
	o.Props = append(o.Props, entry)
}

// Delete removes the own property key, reporting whether it existed.
func (o *Obj) Delete(key Atom) bool {
	i, ok := o.Find(key)
	if !ok {
		return false
	}
	o.Props = append(o.Props[:i], o.Props[i+1:]...)
	return true
}

// IsCallable reports whether the object can be called.
func (o *Obj) IsCallable() bool { return o.Kind.IsCallable() }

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

// Frame is one active call on the VM call stack.
type Frame struct {
	Kind  FrameKind
	Proto *FuncProto
	// Callee is the called function object, or NoID.
	Callee ID
	PC     uint32
	// Base is the frame's first stack slot.
	Base uint32
	This Value
	// Site is where the frame was called from, when HasSite.
	Site    CallSite
	HasSite bool
	// Name labels a native or host frame in stack traces.
	Name string
	// Coroutine is the coroutine a FrameAsync frame runs.
	Coroutine uint32
}

// SavedCoroutine is the state of a suspended coroutine: its frames and the
// stack slots they own.
type SavedCoroutine struct {
	Frames []Frame
	Stack  []Value
}

// Coroutine is an async function or generator that can suspend.
type Coroutine struct {
	Saved *SavedCoroutine
	// Promise is the async function's result promise, or NoID.
	Promise   ID
	Async     bool
	Generator bool
	Running   bool
	Done      bool
}

// Thrown is a JS exception propagating through Go code, with where it was thrown.
type Thrown struct {
	Value   Value
	Site    CallSite
	HasSite bool
	// Trace is the rendered stack, when one was captured.
	Trace string
}

// Error implements error.
func (t *Thrown) Error() string {
	if t.Trace != "" {
		return t.Trace
	}
	return "uncaught exception"
}

// ---------------------------------------------------------------------------
// Limits and diagnostics

// Clock selects the time source run limits are measured with.
type Clock uint8

// Clocks.
const (
	ClockWall Clock = iota
	ClockThreadCPU
)

// Default limit values.
const (
	DefaultTimeoutMS      uint64 = 10_000
	DefaultMaxOutputBytes uint64 = 1 << 20
	DefaultMaxHeapBytes   uint64 = 256 << 20
	DefaultMaxValueDepth  uint64 = 1024
	DefaultMaxSourceBytes uint64 = 4 << 20
)

// Limits bounds a VM run. A zero field means no limit.
type Limits struct {
	TimeoutMS      uint64
	MaxOutputBytes uint64
	MaxHeapBytes   uint64
	// SliceMS bounds one uninterrupted stretch of execution.
	SliceMS        uint64
	Clock          Clock
	MaxValueDepth  uint64
	MaxSourceBytes uint64
	MaxSteps       uint64
}

// DefaultLimits returns the limits a run gets unless configured otherwise.
func DefaultLimits() Limits {
	return Limits{
		TimeoutMS:      DefaultTimeoutMS,
		MaxOutputBytes: DefaultMaxOutputBytes,
		MaxHeapBytes:   DefaultMaxHeapBytes,
		Clock:          ClockWall,
		MaxValueDepth:  DefaultMaxValueDepth,
		MaxSourceBytes: DefaultMaxSourceBytes,
	}
}

// DiagnosticKind classifies a failed run.
type DiagnosticKind uint8

// Diagnostic kinds.
const (
	DiagSyntaxError DiagnosticKind = iota
	DiagTypeError
	DiagReferenceError
	DiagRangeError
	// DiagUncaught is any other uncaught exception.
	DiagUncaught
	DiagTimeout
	DiagOutputLimit
	DiagHeapLimit
	DiagStepLimit
	DiagHostError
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

// Diagnostic describes why a run failed.
type Diagnostic struct {
	Kind    DiagnosticKind
	Message string
	// Stack is the rendered JS stack, when known.
	Stack       string
	Suggestions []string
}

// Error implements error.
func (d *Diagnostic) Error() string { return d.Kind.String() + ": " + d.Message }

// ---------------------------------------------------------------------------
// Host values

// HostString is text crossing the host boundary.
type HostString struct {
	text string
}

// NewHostString wraps text.
func NewHostString(text string) HostString { return HostString{text: text} }

// String returns the text.
func (s HostString) String() string { return s.text }

// Len returns the text's UTF-8 byte length.
func (s HostString) Len() int { return len(s.text) }

// HostValueKind discriminates a HostValue.
type HostValueKind uint8

// Host value kinds.
const (
	HostUndefined HostValueKind = iota
	HostNull
	HostBool
	HostNumber
	HostText
	HostBigInt
	HostArray
	HostObject
	HostBytes
	HostError
	// HostMap and HostSet are a Map's entries (Pairs) and a Set's items (Items).
	HostMap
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
	// HostInterrupt, thrown by a host function, interrupts the whole run.
	HostInterrupt
	// HostHole is an array hole.
	HostHole
)

// HostEntry is one key/value pair of a host object.
type HostEntry struct {
	Key   string
	Value HostValue
}

// HostPair is one entry of a host Map.
type HostPair struct {
	Key   HostValue
	Value HostValue
}

// HostValue is a value exchanged with host functions, copied out of the VM.
type HostValue struct {
	Kind HostValueKind
	Bool bool
	Num  float64
	Str  HostString
	Big  *big.Int
	// Items holds an array's or a Set's items.
	Items []HostValue
	// Entries holds an object's fields, an error's own fields, or a function's
	// own properties.
	Entries []HostEntry
	// Pairs holds a Map's entries.
	Pairs []HostPair
	Bytes []byte
	// ErrName and Str carry a HostError's name and message; Cause its cause.
	ErrName string
	Cause   *HostValue
	// Func, Durable and Namespace carry the payload of their kinds.
	Func      *HostFunction
	Durable   *DurableFunction
	Namespace *Namespace
}

// HostResult is the outcome of a host function call: its value, a failure
// (Err), a value it threw (Thrown), or, for a synchronous call, work it left
// pending, whose result settles a promise the program gets (Pending).
type HostResult struct {
	Value   HostValue
	Err     *Diagnostic
	Thrown  *HostValue
	Pending <-chan HostResult
}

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

// Realm holds a VM's intrinsic objects.
type Realm struct {
	Global        ID
	ObjectProto   ID
	FunctionProto ID
	ArrayProto    ID
	PromiseProto  ID
	ErrorProto    ID
	// ErrorProtos maps a native error name ("TypeError") to its prototype.
	ErrorProtos map[string]ID
}

// SnapshotNative registers a built-in by name, so a snapshot can name natives
// instead of storing code pointers.
type SnapshotNative struct {
	Name string
	Fn   NativeFunc
}

// Names caches atoms the VM uses often.
type Names struct {
	Length      Atom
	Name        Atom
	Message     Atom
	Stack       Atom
	Prototype   Atom
	Constructor Atom
	Then        Atom
}

// Job is a queued promise reaction.
type Job struct {
	Reaction Reaction
	State    PromiseState
	Value    Value
}

// nativeErrorNames lists the error constructors the realm makes prototypes for.
var nativeErrorNames = []string{"TypeError", "RangeError", "SyntaxError", "ReferenceError", "EvalError", "URIError"}

// Formatting bounds for FormatValue.
const (
	formatMaxDepth = 2
	formatMaxItems = 100
)

// VM is the state of one IsoJS virtual machine.
type VM struct {
	Host   *RunHost
	Limits Limits
	Atoms  *Strings
	Names  Names
	Realm  Realm

	Heap       []Obj
	BigInts    []BigNum
	Cells      []Value
	Stack      []Value
	Frames     []Frame
	Coroutines []Coroutine
	Globals    map[Atom]Value
	Jobs       []Job
	Natives    []SnapshotNative
	Logs       []string
	Fatal      *Diagnostic
	// CurrentCallee is the native function object being called, or NoID.
	CurrentCallee ID
	Steps         uint64

	// Protos holds the loaded function prototypes; Protos[0] is the program body.
	Protos []*FuncProto
	// Code is the main program's source; FileName names it in stacks and
	// LineOffset counts wrapper lines before it.
	Code       string
	FileName   string
	LineOffset uint32
	// Loaded holds the sources of loaded modules; source n is Loaded[n-1].
	Loaded []ModuleSource
	// ProgramSpan limits which offsets of Code are the program's own lines;
	// nil means all of them.
	ProgramSpan *TextSpan
	// LastThrown records the value the run last saw thrown and where.
	LastThrown *Thrown
	// Pinned holds values the host keeps alive.
	Pinned []Value

	// Heap accounting: the meter, the lines logged and their size, the heap
	// size measured last, and what the fresh runtime made.
	HeapMeter    *HeapMeter
	LogBytes     uint64
	LogDropped   int
	HeapBytes    uint64
	BaseHeapLen  int
	BaseStrings  int
	BaseAtoms    int
	LazyBuiltins []ID
	// StopRequested asks the run to stop at its next check.
	StopRequested bool
	// Finished marks a run that has its outcome.
	Finished bool
	// Replaying marks a run replaying a saved state, which does not measure at waits.
	Replaying bool

	// Invoke runs a bytecode closure; Call fails for closures when it is nil.
	Invoke func(vm *VM, callee ID, this Value, args []Value) (Value, error)
	// Resume continues a coroutine an awaited promise settled.
	Resume func(vm *VM, coroutine uint32, state PromiseState, v Value) error
}

// NewVM returns a VM with its realm set up. A nil host or atom table gets a
// fresh default.
func NewVM(host *RunHost, limits Limits, atoms *Strings) *VM {
	if host == nil {
		host = BareRunHost()
	}
	if atoms == nil {
		atoms = FreshStrings()
	}
	vm := &VM{Host: host, Limits: limits, Atoms: atoms, Globals: make(map[Atom]Value), CurrentCallee: NoID}
	vm.Names = Names{
		Length:      atoms.Intern("length"),
		Name:        atoms.Intern("name"),
		Message:     atoms.Intern("message"),
		Stack:       atoms.Intern("stack"),
		Prototype:   atoms.Intern("prototype"),
		Constructor: atoms.Intern("constructor"),
		Then:        atoms.Intern("then"),
	}
	vm.setupRealm()

	// What setup made is the fresh runtime's, which heap measurement skips.
	vm.FileName = DefaultFileName
	vm.BaseHeapLen = len(vm.Heap)
	vm.BaseStrings = atoms.Len()
	vm.BaseAtoms = atoms.AtomCount()
	return vm
}

// DefaultFileName names the main program in stack lines.
const DefaultFileName = "main.js"

// setupRealm allocates the intrinsic prototypes and the global object.
func (vm *VM) setupRealm() {
	r := &vm.Realm
	r.ObjectProto = vm.Alloc(NewObj(KindOrdinary, NoID))
	r.FunctionProto = vm.Alloc(NewObj(KindOrdinary, r.ObjectProto))
	r.ArrayProto = vm.Alloc(NewObj(KindOrdinary, r.ObjectProto))
	r.PromiseProto = vm.Alloc(NewObj(KindOrdinary, r.ObjectProto))
	r.ErrorProto = vm.Alloc(NewObj(KindOrdinary, r.ObjectProto))
	r.Global = vm.Alloc(NewObj(KindOrdinary, r.ObjectProto))

	// Each prototype names its error and starts with an empty message.
	hidden := PropWritable | PropConfigurable
	vm.DefineProp(r.ErrorProto, vm.Names.Name, vm.NewString("Error"), hidden)
	vm.DefineProp(r.ErrorProto, vm.Names.Message, vm.NewString(""), hidden)
	r.ErrorProtos = make(map[string]ID, len(nativeErrorNames)+1)
	r.ErrorProtos["Error"] = r.ErrorProto
	for _, name := range nativeErrorNames {
		p := vm.Alloc(NewObj(KindOrdinary, r.ErrorProto))
		vm.DefineProp(p, vm.Names.Name, vm.NewString(name), hidden)
		vm.DefineProp(p, vm.Names.Message, vm.NewString(""), hidden)
		r.ErrorProtos[name] = p
	}
}

// Alloc adds an object to the heap and returns its id.
func (vm *VM) Alloc(o Obj) ID {
	vm.Heap = append(vm.Heap, o)
	return ID(len(vm.Heap) - 1)
}

// GetObj returns the object id, or nil when id is not allocated.
func (vm *VM) GetObj(id ID) *Obj {
	if int64(id) >= int64(len(vm.Heap)) {
		return nil
	}
	return &vm.Heap[id]
}

// SetObj replaces the object id.
func (vm *VM) SetObj(id ID, o Obj) {
	if int64(id) < int64(len(vm.Heap)) {
		vm.Heap[id] = o
	}
}

// NewString stores text and returns a string value for it.
func (vm *VM) NewString(text string) Value { return StrValue(vm.Atoms.Alloc(text)) }

// Text returns the text of a string value, or "" for any other value.
func (vm *VM) Text(v Value) string {
	if id, ok := v.AsStr(); ok {
		return vm.Atoms.Get(id)
	}
	return ""
}

// NewBigInt adds n to the BigInt table and returns a value for it.
func (vm *VM) NewBigInt(n *big.Int) Value {
	vm.BigInts = append(vm.BigInts, BigNum{Int: new(big.Int).Set(n)})
	return BigValue(uint32(len(vm.BigInts) - 1))
}

// NewObject allocates an ordinary object inheriting from Object.prototype.
func (vm *VM) NewObject() ID { return vm.Alloc(NewObj(KindOrdinary, vm.Realm.ObjectProto)) }

// NewArray allocates an array holding a copy of items.
func (vm *VM) NewArray(items []Value) ID {
	o := NewObj(KindArray, vm.Realm.ArrayProto)
	o.Elems = append([]Value(nil), items...)
	return vm.Alloc(o)
}

// NewPromise allocates a pending promise.
func (vm *VM) NewPromise() ID {
	o := NewObj(KindPromise, vm.Realm.PromiseProto)
	o.Promise = &Promise{}
	return vm.Alloc(o)
}

// NewNative allocates a built-in function object.
func (vm *VM) NewNative(name string, length uint32, fn NativeFunc) ID {
	o := NewObj(KindNative, vm.Realm.FunctionProto)
	o.Native = &NativeFn{Name: name, Length: length, Fn: fn}
	id := vm.Alloc(o)
	vm.DefineProp(id, vm.Names.Length, NumValue(float64(length)), PropConfigurable)
	vm.DefineProp(id, vm.Names.Name, vm.NewString(name), PropConfigurable)
	return id
}

// NewError allocates an error object of the named constructor (falling back
// to Error) with message.
func (vm *VM) NewError(name, message string) ID {
	proto, ok := vm.Realm.ErrorProtos[name]
	if !ok {
		proto = vm.Realm.ErrorProto
	}
	id := vm.Alloc(NewObj(KindError, proto))
	vm.DefineProp(id, vm.Names.Message, vm.NewString(message), PropWritable|PropConfigurable)
	return id
}

// Throw returns a *Thrown carrying a new error of the named constructor.
func (vm *VM) Throw(name, message string) error {
	return &Thrown{Value: ObjValue(vm.NewError(name, message)), Trace: name + ": " + message}
}

// DefineProp defines or replaces the own data property key of id.
func (vm *VM) DefineProp(id ID, key Atom, v Value, flags PropFlags) {
	if o := vm.GetObj(id); o != nil {
		o.Put(key, v, flags)
	}
}

// DefineAccessor defines or replaces the own accessor property key of id.
func (vm *VM) DefineAccessor(id ID, key Atom, getter, setter Value, flags PropFlags) {
	o := vm.GetObj(id)
	if o == nil {
		return
	}
	entry := PropEntry{Key: key, Flags: flags | PropAccessor, Accessor: &Accessor{Get: getter, Set: setter}}
	if i, ok := o.Find(key); ok {
		o.Props[i] = entry
		return
	}
	o.Props = append(o.Props, entry)
}

// Lookup finds key on id or its prototype chain without running getters.
func (vm *VM) Lookup(id ID, key Atom) (PropEntry, bool) {
	// Bound the walk by the heap size so a prototype cycle cannot loop forever.
	for steps := 0; id != NoID && steps <= len(vm.Heap); steps++ {
		o := vm.GetObj(id)
		if o == nil {
			break
		}
		if p, ok := o.Own(key); ok {
			return p, true
		}
		id = o.Proto
	}
	return PropEntry{}, false
}

// Get reads key from id, running a getter with id as the receiver.
func (vm *VM) Get(id ID, key Atom) (Value, error) {
	p, ok := vm.Lookup(id, key)
	if !ok {
		return UndefValue(), nil
	}
	if p.Flags&PropAccessor == 0 {
		return p.Value, nil
	}
	if p.Accessor == nil || !vm.IsCallable(p.Accessor.Get) {
		return UndefValue(), nil
	}
	return vm.Call(p.Accessor.Get, ObjValue(id), nil)
}

// IsCallable reports whether v is a function.
func (vm *VM) IsCallable(v Value) bool {
	id, ok := v.AsObj()
	if !ok {
		return false
	}
	o := vm.GetObj(id)
	return o != nil && o.IsCallable()
}

// IsTruthy reports the boolean conversion of v.
func (vm *VM) IsTruthy(v Value) bool { return v.IsTruthy(vm.Atoms, vm.BigInts) }

// maxBoundDepth bounds how many bind layers Call unwraps.
const maxBoundDepth = 10_000

// Call calls fn with receiver this and args.
func (vm *VM) Call(fn Value, this Value, args []Value) (Value, error) {
	for depth := 0; depth < maxBoundDepth; depth++ {
		id, ok := fn.AsObj()
		o := vm.GetObj(id)
		if !ok || o == nil || !o.IsCallable() {
			return UndefValue(), vm.Throw("TypeError", vm.FormatValue(fn)+" is not a function")
		}
		switch o.Kind {
		case KindNative:
			// Natives read their own payload through CurrentCallee.
			prev := vm.CurrentCallee
			vm.CurrentCallee = id
			defer func() { vm.CurrentCallee = prev }()
			return o.Native.Fn(vm, this, args)
		case KindBound:
			// Unwrap one bind layer and call its target.
			b := o.Bound
			this = b.This
			args = append(append([]Value(nil), b.Args...), args...)
			fn = ObjValue(b.Target)
		default:
			if vm.Invoke == nil {
				return UndefValue(), vm.Throw("TypeError", "bytecode functions cannot run in this VM")
			}
			return vm.Invoke(vm, id, this, args)
		}
	}
	return UndefValue(), vm.Throw("RangeError", "Maximum call stack size exceeded")
}

// promiseOf returns the payload of the promise id, or nil.
func (vm *VM) promiseOf(id ID) *Promise {
	if o := vm.GetObj(id); o != nil && o.Kind == KindPromise {
		return o.Promise
	}
	return nil
}

// Subscribe adds a reaction to the promise id, queueing it at once when the
// promise has already settled.
func (vm *VM) Subscribe(id ID, r Reaction) {
	p := vm.promiseOf(id)
	if p == nil {
		return
	}
	p.Handled = true
	if p.State == PromisePending {
		p.Reactions = append(p.Reactions, r)
		return
	}
	vm.Jobs = append(vm.Jobs, Job{Reaction: r, State: p.State, Value: p.Result})
}

// settle fixes the state of a pending promise and queues its reactions.
func (vm *VM) settle(id ID, state PromiseState, v Value) {
	p := vm.promiseOf(id)
	if p == nil || p.State != PromisePending {
		return
	}
	p.State, p.Result = state, v
	for _, r := range p.Reactions {
		vm.Jobs = append(vm.Jobs, Job{Reaction: r, State: state, Value: v})
	}
	p.Reactions = nil
}

// ResolvePromise resolves the promise id with v: adopting v's state when it
// is a promise or thenable, else fulfilling with it.
func (vm *VM) ResolvePromise(id ID, v Value) error {
	p := vm.promiseOf(id)
	if p == nil || p.State != PromisePending {
		return nil
	}
	target, isObj := v.AsObj()
	if !isObj {
		vm.settle(id, PromiseFulfilled, v)
		return nil
	}
	if target == id {
		vm.settle(id, PromiseRejected, ObjValue(vm.NewError("TypeError", "Chaining cycle detected for promise")))
		return nil
	}

	// A native promise is adopted directly.
	if vm.promiseOf(target) != nil {
		vm.Subscribe(target, Reaction{Kind: ReactionCallback, Derived: id, Callback: func(vm *VM, s PromiseState, r Value) error {
			if s == PromiseFulfilled {
				return vm.ResolvePromise(id, r)
			}
			return vm.RejectPromise(id, r)
		}})
		return nil
	}

	// A thenable is adopted through its then method; any other object fulfills.
	then, err := vm.Get(target, vm.Names.Then)
	if err != nil {
		return vm.rejectWith(id, err)
	}
	if !vm.IsCallable(then) {
		vm.settle(id, PromiseFulfilled, v)
		return nil
	}
	resolve := vm.NewNative("", 1, func(vm *VM, _ Value, args []Value) (Value, error) {
		return UndefValue(), vm.ResolvePromise(id, argAt(args, 0))
	})
	reject := vm.NewNative("", 1, func(vm *VM, _ Value, args []Value) (Value, error) {
		return UndefValue(), vm.RejectPromise(id, argAt(args, 0))
	})
	vm.Jobs = append(vm.Jobs, Job{State: PromiseFulfilled, Reaction: Reaction{Kind: ReactionCallback, Derived: NoID,
		Callback: func(vm *VM, _ PromiseState, _ Value) error {
			if _, err := vm.Call(then, v, []Value{ObjValue(resolve), ObjValue(reject)}); err != nil {
				return vm.rejectWith(id, err)
			}
			return nil
		}}})
	return nil
}

// RejectPromise rejects the promise id with reason.
func (vm *VM) RejectPromise(id ID, reason Value) error {
	vm.settle(id, PromiseRejected, reason)
	return nil
}

// rejectWith rejects id with a thrown error, passing on any other failure.
func (vm *VM) rejectWith(id ID, err error) error {
	var thrown *Thrown
	if errors.As(err, &thrown) {
		p := vm.promiseOf(id)
		if p != nil && p.State == PromisePending {
			p.Thrown = thrown
		}
		return vm.RejectPromise(id, thrown.Value)
	}
	return err
}

// argAt returns args[i], or undefined past the end.
func argAt(args []Value, i int) Value {
	if i < len(args) {
		return args[i]
	}
	return UndefValue()
}

// RunJobs drains the job queue, including jobs queued while it runs.
func (vm *VM) RunJobs() error {
	for len(vm.Jobs) > 0 {
		job := vm.Jobs[0]
		vm.Jobs = vm.Jobs[1:]
		if err := vm.runJob(job); err != nil {
			return err
		}
	}
	return nil
}

// runJob runs one promise reaction.
func (vm *VM) runJob(job Job) error {
	r := job.Reaction
	switch r.Kind {
	case ReactionCallback:
		return r.Callback(vm, job.State, job.Value)
	case ReactionAwait:
		if vm.Resume == nil {
			return errors.New("no coroutine runner to resume an await")
		}
		return vm.Resume(vm, r.Coroutine, job.State, job.Value)
	}

	// A Then reaction calls its handler, or passes the settlement through.
	handler := r.OnFulfilled
	if job.State == PromiseRejected {
		handler = r.OnRejected
	}
	if !vm.IsCallable(handler) {
		if r.Derived == NoID {
			return nil
		}
		if job.State == PromiseFulfilled {
			return vm.ResolvePromise(r.Derived, job.Value)
		}
		return vm.RejectPromise(r.Derived, job.Value)
	}
	result, err := vm.Call(handler, UndefValue(), []Value{job.Value})
	if r.Derived == NoID {
		return ignoreThrown(err)
	}
	if err != nil {
		return vm.rejectWith(r.Derived, err)
	}
	return vm.ResolvePromise(r.Derived, result)
}

// ignoreThrown drops a JS exception, keeping any other failure.
func ignoreThrown(err error) error {
	var thrown *Thrown
	if errors.As(err, &thrown) {
		return nil
	}
	return err
}

// RootIDs returns the objects the VM reaches directly: its intrinsics,
// globals, stacks, frames, coroutines and queued jobs.
func (vm *VM) RootIDs() []ID {
	var roots []ID
	add := func(v Value) {
		if id, ok := v.AsObj(); ok {
			roots = append(roots, id)
		}
	}
	r := vm.Realm
	roots = append(roots, r.Global, r.ObjectProto, r.FunctionProto, r.ArrayProto, r.PromiseProto, r.ErrorProto)
	for _, name := range nativeErrorNames {
		if id, ok := r.ErrorProtos[name]; ok {
			roots = append(roots, id)
		}
	}
	for _, v := range vm.Globals {
		add(v)
	}
	for _, v := range vm.Cells {
		add(v)
	}
	for _, v := range vm.Stack {
		add(v)
	}
	addFrames := func(frames []Frame) {
		for _, f := range frames {
			if f.Callee != NoID {
				roots = append(roots, f.Callee)
			}
			add(f.This)
		}
	}
	addFrames(vm.Frames)
	for _, c := range vm.Coroutines {
		if c.Promise != NoID {
			roots = append(roots, c.Promise)
		}
		if c.Saved != nil {
			addFrames(c.Saved.Frames)
			for _, v := range c.Saved.Stack {
				add(v)
			}
		}
	}
	for _, j := range vm.Jobs {
		add(j.Value)
		add(j.Reaction.OnFulfilled)
		add(j.Reaction.OnRejected)
		if j.Reaction.Derived != NoID {
			roots = append(roots, j.Reaction.Derived)
		}
	}
	return roots
}

// FormatValue renders v the way console.log shows it.
func (vm *VM) FormatValue(v Value) string {
	var b strings.Builder
	vm.formatValue(&b, v, 0, true, map[ID]bool{})
	return b.String()
}

// formatValue writes v; top selects bare strings over quoted ones.
func (vm *VM) formatValue(b *strings.Builder, v Value, depth int, top bool, seen map[ID]bool) {
	switch v.Kind {
	case ValUndef, ValUninit:
		b.WriteString("undefined")
	case ValNull:
		b.WriteString("null")
	case ValBool:
		b.WriteString(strconv.FormatBool(v.Bool))
	case ValNum:
		b.WriteString(FormatNumber(v.Num))
	case ValStr:
		if top {
			b.WriteString(vm.Text(v))
		} else {
			b.WriteString(strconv.Quote(vm.Text(v)))
		}
	case ValSym:
		fmt.Fprintf(b, "Symbol(%s)", vm.Atoms.AtomStr(Atom(v.Ref)))
	case ValBig:
		if int(v.Ref) < len(vm.BigInts) {
			b.WriteString(vm.BigInts[v.Ref].String())
		}
		b.WriteByte('n')
	case ValObj:
		vm.formatObject(b, ID(v.Ref), depth, seen)
	}
}

// formatObject writes an object, guarding against cycles and deep nesting.
func (vm *VM) formatObject(b *strings.Builder, id ID, depth int, seen map[ID]bool) {
	o := vm.GetObj(id)
	if o == nil {
		b.WriteString("[object]")
		return
	}
	if seen[id] {
		b.WriteString("[Circular]")
		return
	}
	switch o.Kind {
	case KindFunction, KindNative, KindBound:
		name, _ := vm.Get(id, vm.Names.Name)
		if text := vm.Text(name); text != "" {
			fmt.Fprintf(b, "[Function: %s]", text)
		} else {
			b.WriteString("[Function (anonymous)]")
		}
		return
	case KindError:
		name, _ := vm.Get(id, vm.Names.Name)
		msg, _ := vm.Get(id, vm.Names.Message)
		b.WriteString(vm.Text(name))
		if m := vm.Text(msg); m != "" {
			b.WriteString(": " + m)
		}
		return
	case KindPromise:
		b.WriteString("Promise { ")
		switch o.Promise.State {
		case PromisePending:
			b.WriteString("<pending>")
		case PromiseRejected:
			b.WriteString("<rejected> ")
			vm.formatValue(b, o.Promise.Result, depth+1, false, seen)
		default:
			vm.formatValue(b, o.Promise.Result, depth+1, false, seen)
		}
		b.WriteString(" }")
		return
	}
	if depth > formatMaxDepth {
		if o.Kind == KindArray {
			b.WriteString("[Array]")
		} else {
			b.WriteString("[Object]")
		}
		return
	}
	seen[id] = true
	defer delete(seen, id)
	if o.Kind == KindArray {
		vm.formatList(b, "[", "]", len(o.Elems), func(i int) {
			vm.formatValue(b, o.Elems[i], depth+1, false, seen)
		})
		return
	}
	// Only enumerable string-keyed data properties are shown.
	var shown []PropEntry
	for _, p := range o.Props {
		if p.Flags&PropEnumerable != 0 && p.Key > SymLast {
			shown = append(shown, p)
		}
	}
	vm.formatList(b, "{", "}", len(shown), func(i int) {
		b.WriteString(vm.Atoms.AtomStr(shown[i].Key) + ": ")
		if shown[i].Flags&PropAccessor != 0 {
			b.WriteString("[Getter/Setter]")
			return
		}
		vm.formatValue(b, shown[i].Value, depth+1, false, seen)
	})
}

// formatList writes n items between open and close, eliding past formatMaxItems.
func (vm *VM) formatList(b *strings.Builder, open, close string, n int, item func(int)) {
	if n == 0 {
		b.WriteString(open + close)
		return
	}
	b.WriteString(open + " ")
	for i := 0; i < n && i < formatMaxItems; i++ {
		if i > 0 {
			b.WriteString(", ")
		}
		item(i)
	}
	if n > formatMaxItems {
		fmt.Fprintf(b, ", ... %d more items", n-formatMaxItems)
	}
	b.WriteString(" " + close)
}

// Number formatting thresholds of Number.prototype.toString.
const (
	maxPlainNumber = 1e21
	minPlainNumber = 1e-6
)

// FormatNumber renders n as JavaScript's Number.prototype.toString does.
func FormatNumber(n float64) string {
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
		return strconv.FormatFloat(n, 'f', -1, 64)
	}
	// Exponent form: Go writes "1e+21" and "1e-07"; JS drops the exponent's leading zeros.
	s := strconv.FormatFloat(n, 'e', -1, 64)
	mant, exp, _ := strings.Cut(s, "e")
	sign := exp[:1]
	exp = strings.TrimLeft(exp[1:], "0")
	return mant + "e" + sign + exp
}
