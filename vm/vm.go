package vm

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"sync/atomic"
	"time"
)

// NativeFn is the signature of a built-in function: it receives the VM, the receiver,
// the arguments, and the Id of the function object being called.
type NativeFn func(v *Vm, this Value, args []Value, callee Id) Res

// Execution limits and fuel accounting constants.
const (
	// MaxDepth is the maximum number of JavaScript frames on the call stack.
	MaxDepth = 10_000
	// MaxObjects is the cap on heap object slots before a run is out of memory.
	MaxObjects = 2_000_000
	// MaxStrings is the cap on string buffer slots before a run is out of memory.
	MaxStrings = 4_000_000
	// MaxNativeDepth bounds nested native-to-bytecode re-entry.
	MaxNativeDepth = 400
	// Fuel is the step count between clock and suspend-request checks.
	Fuel int32 = 20_000
	// HandoverFuel is the step count after which queued host calls are started.
	// A loop back-edge, a function call, or a job costs one step.
	HandoverFuel int32 = 10_000
	// NativeFuel is the cost of one native function call.
	NativeFuel int32 = 50
)

// NoYield marks a generator frame that has not yet reached its first yield.
const NoYield uint32 = math.MaxUint32

// Generator request kinds, as delegation and async generator queues number them.
const (
	ReqNext   uint8 = 0
	ReqThrow  uint8 = 1
	ReqReturn uint8 = 2
)

// MaxArrayItems bounds the length any array may take: a dense index write, a length assignment, the Array
// constructor, and JSON.parse all fail with RangeError "Invalid array length" past it.
const MaxArrayItems = 1 << 24

// elementBytes approximates the heap cost of one array element for the heap meter.
const elementBytes uint64 = 16

// Handler is an active try/catch or try/finally region: where to jump and the stack height to restore.
type Handler struct {
	PC uint32
	SP uint32
}

// FrameKindTag discriminates the variants of FrameKind.
type FrameKindTag uint8

const (
	// FrameKindNormal is an ordinary function activation.
	FrameKindNormal FrameKindTag = iota
	// FrameKindAsync is an async function activation bound to a coroutine.
	FrameKindAsync
	// FrameKindGenerator is a running generator body.
	FrameKindGenerator
	// FrameKindNative is a built-in that calls back into the program.
	FrameKindNative
)

// FrameKind describes what kind of activation a Frame is and its variant payload.
type FrameKind struct {
	Tag FrameKindTag
	// Coroutine is the coroutine index of an async frame.
	Coroutine uint32
	// GenID and Resume describe a generator frame.
	GenID  Id
	Resume Resume
	// NativeOp and Sub identify a native frame's family and step.
	NativeOp uint8
	Sub      uint16
}

// ResumeKind discriminates how a resumed generator reports back to its resumer.
type ResumeKind uint8

const (
	// ResumeIter hands values to the iteration instruction the resumer stopped at.
	ResumeIter ResumeKind = iota
	// ResumeDelegate hands values to a yield* delegation.
	ResumeDelegate
	// ResumeCollect appends each yielded value to an array and keeps running.
	ResumeCollect
	// ResumeResult wraps values as iterator result objects for a direct next() call.
	ResumeResult
	// ResumeNative hands values to the native frame that resumed the generator.
	ResumeNative
)

// Resume describes how a generator resumed from bytecode hands its yields and completion back.
type Resume struct {
	Tag ResumeKind
	// CollectID is the target array for ResumeCollect.
	CollectID Id
}

// Frame is one activation record on the VM call stack.
type Frame struct {
	Func   *FuncProto
	PC     int
	Base   int
	Upvals []uint32
	// HBase is where this frame's exception handlers start in the handler stack.
	HBase uint32
	// Extra holds arguments beyond the declared parameters, for rest parameters and arguments.
	Extra []Value
	Argc  uint32
	Kind  FrameKind
	// IsBase marks a frame whose completion returns from Run rather than to a caller frame.
	IsBase bool
	// Pinned marks a reusable callback frame owned by a CallbackRunner (not returned to spareFrames).
	Pinned bool
	// YieldPC is where a generator frame last yielded, or NoYield.
	YieldPC uint32
	// Depth counts the frames toward the call-stack limit up to and including this one.
	Depth uint32
}

// SavedFrame is a suspended frame with its stack segment and exception handlers.
type SavedFrame struct {
	Frame    *Frame
	Stack    []Slot
	Handlers []Handler
	Started  bool
	// Above holds frames parked together with Frame, relative to its base.
	Above []*Frame
	// Splits records, per generator frame among Above, where its own stack starts.
	Splits [][2]uint32
}

// ExitKind discriminates how Run left its base frame.
type ExitKind uint8

const (
	// ExitReturn means the base frame returned Value.
	ExitReturn ExitKind = iota
	// ExitYield means the base generator frame yielded Value.
	ExitYield
	// ExitSuspend means a suspend request stopped the run at a loop back-edge.
	ExitSuspend
)

// Exit reports how Run left its base frame.
type Exit struct {
	Kind  ExitKind
	Value Value
}

// Coroutine is a suspended async function and the promise it settles.
type Coroutine struct {
	Saved *SavedFrame
	// Promise is the coroutine's result promise, or NoID.
	Promise Id
}

// ReactionKind discriminates the variants of Reaction.
type ReactionKind uint8

const (
	// ReactionThen calls OnFul or OnRej and settles Derived with the result.
	ReactionThen ReactionKind = iota
	// ReactionAwait resumes Coroutine.
	ReactionAwait
	// ReactionResolve settles Target the same way, if it is still pending.
	ReactionResolve
	// ReactionComb records one input of a promise combinator Comb at Index.
	ReactionComb
	// ReactionFinally calls Cleanup and passes the original outcome to Derived.
	ReactionFinally
	// ReactionRestore settles Derived with the stored Outcome.
	ReactionRestore
	// ReactionProgram records the program's outcome.
	ReactionProgram
	// ReactionCross resumes the host crossing Target that awaited.
	ReactionCross
	// ReactionAwaitGen resumes the async generator GenID suspended at an await.
	ReactionAwaitGen
	// ReactionGenReturn answers async generator GenID's return request.
	ReactionGenReturn
	// ReactionFromSync answers Made with an iterator result; on rejection closes Close.
	ReactionFromSync
)

// Reaction is what happens when a promise settles.
type Reaction struct {
	Kind      ReactionKind
	OnFul     Value
	OnRej     Value
	Derived   Id
	Coroutine uint32
	Target    Id
	Comb      Id
	Index     uint32
	Cleanup   Value
	Outcome   Res
	GenID     Id
	Made      Id
	Done      bool
	// Close is the iterator to close on rejection, or NoID.
	Close Id
}

// JobKind discriminates the variants of Job.
type JobKind uint8

const (
	// JobReaction runs a Reaction with a settled Outcome.
	JobReaction JobKind = iota
	// JobThenable calls Then on Thenable to resolve Promise.
	JobThenable
)

// Job is one microtask.
type Job struct {
	Kind     JobKind
	Reaction Reaction
	Outcome  Res
	// Thrown records where a rejection's reason was thrown, if known.
	Thrown   *Thrown
	Promise  Id
	Thenable Value
	Then     Value
}

// InboxEntry is a host settlement waiting to be delivered to its promise.
type InboxEntry struct {
	Promise    Id
	Settlement Settlement
}

// Names holds the atoms of property names the VM uses directly.
type Names struct {
	Length      Atom
	Name        Atom
	Prototype   Atom
	Constructor Atom
	Message     Atom
	Next        Atom
	Done        Atom
	Value       Atom
	Then        Atom
	ToString    Atom
	ValueOf     Atom
	ToJSON      Atom
	Size        Atom
	Return      Atom
	Cause       Atom
	Stack       Atom
	Status      Atom
	Reason      Atom
	Errors      Atom
	ByteLength  Atom
	ByteOffset  Atom
	Buffer      Atom
}

// Realm holds the intrinsic objects of a VM.
type Realm struct {
	ObjectProto                 Id
	FunctionProto               Id
	ArrayProto                  Id
	StringProto                 Id
	NumberProto                 Id
	BooleanProto                Id
	SymbolProto                 Id
	ErrorProto                  Id
	TypeErrorProto              Id
	RangeErrorProto             Id
	SyntaxErrorProto            Id
	ReferenceErrorProto         Id
	AggregateErrorProto         Id
	PromiseProto                Id
	PromiseThen                 Id
	MapProto                    Id
	SetProto                    Id
	GeneratorProto              Id
	ArgumentsValues             Id
	AsyncGeneratorProto         Id
	GeneratorFunctionProto      Id
	AsyncFunctionProto          Id
	AsyncGeneratorFunctionProto Id
	AsyncFromSyncProto          Id
	// GeneratorNext is the built-in next of generators, or NoID.
	GeneratorNext Id
	IterProto     Id

	// URIErrorProto is the prototype of errors thrown by the URI functions.
	URIErrorProto Id
	// BytesProtos holds the prototype of each byte view kind, indexed by its
	// element code: the typed arrays, ArrayBuffer, and DataView.
	BytesProtos [NumByteKinds]Id
	// DecoderProto is TextDecoder.prototype.
	DecoderProto Id
	// BigIntProto is BigInt.prototype, or NoID until builtins/bigint is set up.
	BigIntProto Id
	// BufferProto is the Node Buffer prototype, or NoID until builtins/buffer is set up.
	BufferProto Id
	// IterHelperProto is %IteratorHelperPrototype%, or NoID until the iterator
	// helpers are set up.
	IterHelperProto Id
}

// FatalError is an error that ends the run, such as a timeout or exhausted memory.
type FatalError struct {
	Kind    DiagnosticKind
	Message string
}

// Vm is the stack machine: heap, strings, operand stack, frames, and the microtask driver.
type Vm struct {
	Heap  Heap
	Cells []Slot
	Atoms Strings
	Stack []Slot
	// Frames is the call stack, innermost last.
	Frames      []*Frame
	spareFrames []*Frame
	// handlers is the exception handlers of all frames, innermost last.
	handlers []Handler

	Realm       Realm
	Names       Names
	Globals     []Value
	GlobalNames []Atom
	GlobalMap   map[Atom]Value
	Consts      []Value
	Protos      []*FuncProto
	templates   []TemplateSite
	// templateObjs is each tagged template site's strings array once made, or NoID.
	templateObjs []Id

	Jobs           []Job
	Inbox          []InboxEntry
	Coroutines     []Coroutine
	freeCoroutines []uint32
	Logs           []string

	Host   RunHost
	Limits Limits
	Start  time.Time
	// budget is the steps left before budgetOut; budgetStart is what it was set to.
	budget      int32
	budgetStart int32

	// Fatal, once set, ends the run at its next check.
	Fatal *FatalError
	// Outcome is the program's result once it has settled.
	Outcome *Res

	nativeDepth int
	runDepth    uint32
	CharStrs    []StrID
	Rng         uint64
	// SuspendWanted asks the run to stop at its next safe point.
	SuspendWanted bool
	// Suspended reports the run stopped for a suspend request.
	Suspended bool
	// interrupted is set from another goroutine (e.g. context cancellation) to
	// abort active JS execution cleanly at the next loop back-edge or call.
	interrupted atomic.Bool
	// RoundtripEvery is the back-edge count between round-trip checkpoints, 0 when off.
	RoundtripEvery uint32
	// ResumableRun lets the next top-level Run stop at a back-edge and continue later.
	ResumableRun bool

	// bigints interns BigInt objects by decimal value.
	bigints map[string]Id
	// BigIntStore holds the BigInt interning table owned by builtins/bigint.
	BigIntStore any
	// HeapMeter tracks allocation against Limits.MaxHeapBytes, if set.
	HeapMeter *HeapMeter
	// Slice tracks the stretch in progress under Limits.SliceMS, if set.
	Slice *SliceState
}

// New creates a VM with the given host, limits, and string table, interning its
// well-known names and creating its intrinsic prototypes.
func New(host RunHost, limits Limits, atoms Strings) *Vm {
	// Intern the well-known property names the VM reads directly.
	if atoms.Interned == nil {
		atoms.Interned = make(map[string]Atom)
	}
	names := Names{
		Length:      atoms.Intern("length"),
		Name:        atoms.Intern("name"),
		Prototype:   atoms.Intern("prototype"),
		Constructor: atoms.Intern("constructor"),
		Message:     atoms.Intern("message"),
		Next:        atoms.Intern("next"),
		Done:        atoms.Intern("done"),
		Value:       atoms.Intern("value"),
		Then:        atoms.Intern("then"),
		ToString:    atoms.Intern("toString"),
		ValueOf:     atoms.Intern("valueOf"),
		ToJSON:      atoms.Intern("toJSON"),
		Size:        atoms.Intern("size"),
		Return:      atoms.Intern("return"),
		Cause:       atoms.Intern("cause"),
		Stack:       atoms.Intern("stack"),
		Status:      atoms.Intern("status"),
		Reason:      atoms.Intern("reason"),
		Errors:      atoms.Intern("errors"),
		ByteLength:  atoms.Intern("byteLength"),
		ByteOffset:  atoms.Intern("byteOffset"),
		Buffer:      atoms.Intern("buffer"),
	}

	// One-character strings for the ASCII range, shared by every character read.
	charStrs := make([]StrID, 128)
	for c := range charStrs {
		charStrs[c] = atoms.Alloc(string(rune(c)))
	}

	// Seed the random source and assemble the VM with empty tables.
	seed := uint64(time.Now().UnixNano())
	if seed == 0 {
		seed = 0x9e3779b97f4a7c15
	}
	v := &Vm{
		Heap:      Heap{Objs: make([]Obj, 0, 320)},
		Atoms:     atoms,
		Stack:     make([]Slot, 0, 128),
		Frames:    make([]*Frame, 0, 64),
		Names:     names,
		GlobalMap: make(map[Atom]Value),
		Host:      host,
		Limits:    limits,
		Start:     time.Now(),
		CharStrs:  charStrs,
		Rng:       seed | 1,
		bigints:   make(map[string]Id),
	}

	// Configure optional meters and the fuel budget.
	if limits.MaxHeapBytes != nil {
		v.HeapMeter = &HeapMeter{Limit: *limits.MaxHeapBytes}
	}
	if limits.SliceMS != nil {
		v.Slice = &SliceState{Start: v.Start}
	}
	if v.Host.Meter.Fuel == 0 {
		v.Host.Meter.Fuel = Fuel
	}
	if v.Host.Meter.Handover == 0 {
		v.Host.Meter.Handover = HandoverFuel
	}
	v.rebudget()
	v.setupRealm()
	return v
}

// setupRealm creates the intrinsic prototype objects every run relies on.
func (v *Vm) setupRealm() {
	// Object.prototype roots the chain; the other prototypes inherit from it.
	r := &v.Realm
	r.ObjectProto = v.Alloc(NewObj(NoID, ObjOrdinary))
	plain := func() Id { return v.Alloc(NewObj(r.ObjectProto, ObjOrdinary)) }
	r.FunctionProto = plain()
	r.ArrayProto = v.Alloc(NewObj(r.ObjectProto, ObjArray))
	r.StringProto = plain()
	r.NumberProto = plain()
	r.BooleanProto = plain()
	r.SymbolProto = plain()
	r.IterProto = plain()
	r.PromiseProto = plain()
	r.MapProto = plain()
	r.SetProto = plain()
	r.GeneratorProto = v.Alloc(NewObj(r.IterProto, ObjOrdinary))
	r.AsyncGeneratorProto = plain()
	r.AsyncFromSyncProto = plain()
	r.GeneratorFunctionProto = v.Alloc(NewObj(r.FunctionProto, ObjOrdinary))
	r.AsyncFunctionProto = v.Alloc(NewObj(r.FunctionProto, ObjOrdinary))
	r.AsyncGeneratorFunctionProto = v.Alloc(NewObj(r.FunctionProto, ObjOrdinary))
	r.PromiseThen = NoID
	r.GeneratorNext = NoID
	r.ArgumentsValues = NoID

	// Error prototypes carry their name and an empty message.
	errProto := func(parent Id, name string) Id {
		// Allocate the prototype and give it hidden name and message properties.
		id := v.Alloc(NewObj(parent, ObjOrdinary))
		props := &v.Heap.Get(id).Props
		props.PushNew(v.Names.Name, v.StaticStr(name), PropHidden)
		props.PushNew(v.Names.Message, v.StaticStr(""), PropHidden)
		return id
	}
	r.ErrorProto = errProto(r.ObjectProto, "Error")
	r.TypeErrorProto = errProto(r.ErrorProto, "TypeError")
	r.RangeErrorProto = errProto(r.ErrorProto, "RangeError")
	r.SyntaxErrorProto = errProto(r.ErrorProto, "SyntaxError")
	r.ReferenceErrorProto = errProto(r.ErrorProto, "ReferenceError")
	r.AggregateErrorProto = errProto(r.ErrorProto, "AggregateError")
	r.URIErrorProto = errProto(r.ErrorProto, "URIError")

	// Prototypes for the host byte views and text codecs, filled in by builtins/bytes.
	for i := range r.BytesProtos {
		r.BytesProtos[i] = plain()
	}
	r.DecoderProto = plain()
	r.BigIntProto = NoID
	r.BufferProto = NoID
	r.IterHelperProto = NoID
}

// ---------- loading ----------

// LoadBigints replaces a program's BigInt constant placeholders with interned BigInt values.
func (v *Vm) LoadBigints(program *Program) {
	for _, bc := range program.BigInts {
		if int(bc.Index) < len(program.Consts) {
			program.Consts[bc.Index] = v.bigVal(bc.Value)
		}
	}
	program.BigInts = nil
}

// Load installs a compiled program's constants, templates, function prototypes, and global slots.
func (v *Vm) Load(program *Program) {
	v.LoadBigints(program)
	v.templateObjs = make([]Id, len(program.Templates))
	for i := range v.templateObjs {
		v.templateObjs[i] = NoID
	}
	v.templates = program.Templates
	v.Consts = program.Consts
	v.Protos = program.Protos

	// Bind each global slot to its current value, or the uninitialized sentinel.
	v.Globals = make([]Value, len(program.Globals))
	for i, a := range program.Globals {
		if val, ok := v.GlobalMap[a]; ok {
			v.Globals[i] = val
		} else {
			v.Globals[i] = UninitValue()
		}
	}
	v.GlobalNames = program.Globals
	if f := v.getObjProp(v.Realm.GeneratorProto, v.Names.Next); f.Kind == KindObj {
		v.Realm.GeneratorNext = f.Obj
	}
}

// bigVal returns the interned BigInt value for n: each distinct value has one object.
func (v *Vm) bigVal(n *big.Int) Value {
	if n == nil {
		n = new(big.Int)
	}
	key := n.String()
	if id, ok := v.bigints[key]; ok {
		return BigValue(id)
	}
	obj := NewObj(NoID, ObjBigInt)
	obj.BigInt = new(big.Int).Set(n)
	id := v.Alloc(obj)
	v.bigints[key] = id
	return BigValue(id)
}

// ---------- allocation ----------

// Alloc stores obj on the heap and returns its Id; past MaxObjects the run is out of memory.
func (v *Vm) Alloc(obj Obj) Id {
	if v.Heap.Len() >= MaxObjects {
		v.OutOfMemory()
	}
	return v.Heap.Push(obj)
}

// newCell allocates an uninitialized cell and returns its index.
func (v *Vm) newCell() uint32 {
	v.Cells = append(v.Cells, UninitValue())
	return uint32(len(v.Cells) - 1)
}

// wantSuspend asks the run to stop at its next safe point.
func (v *Vm) wantSuspend() {
	v.SuspendWanted = true
}

// stringsFull reports out of memory when the string table is at MaxStrings live slots.
func (v *Vm) stringsFull() {
	if v.Atoms.AtLimit(MaxStrings) {
		v.OutOfMemory()
	}
}

// OutOfMemory records a fatal memory failure; the run ends at its next fuel check.
func (v *Vm) OutOfMemory() {
	if v.Fatal == nil {
		v.Fatal = &FatalError{Kind: DiagnosticExecutionFailure, Message: "Execution exceeded its memory limit."}
		v.stopSoon()
	}
}

// stopSoon makes the next step check the clock, where a fatal error ends the run.
func (v *Vm) stopSoon() {
	v.settleBudget()
	v.Host.Meter.Fuel = 1
	v.rebudget()
}

// chargeHeap adds n bytes to the heap meter's allocation debt, if metering.
func (v *Vm) chargeHeap(n uint64) {
	if v.HeapMeter != nil {
		v.HeapMeter.Debt += n
	}
}

// NewObject allocates an ordinary object inheriting from Object.prototype.
func (v *Vm) NewObject() Id {
	return v.Alloc(NewObj(v.Realm.ObjectProto, ObjOrdinary))
}

// NewArray allocates an array holding items.
func (v *Vm) NewArray(items []Value) Value {
	v.chargeHeap(elementBytes * uint64(len(items)))
	obj := NewObj(v.Realm.ArrayProto, ObjArray)
	obj.Items = items
	return ObjValue(v.Alloc(obj))
}

// NsRef makes a new namespace reference value for path.
func (v *Vm) NsRef(path NsPath) Value {
	obj := NewObj(v.Realm.FunctionProto, ObjNamespace)
	p := path
	obj.Ns = &p
	return ObjValue(v.Alloc(obj))
}

// ---------- strings ----------

// CharStr returns the one-code-unit string for c, shared for ASCII.
func (v *Vm) CharStr(c uint16) Value {
	if int(c) < len(v.CharStrs) {
		return StrValue(v.CharStrs[c])
	}
	return v.StringVal(FromUTF16Units([]uint16{c}))
}

// ConcatStrs returns the concatenation of parts.
func (v *Vm) ConcatStrs(parts []StrID) Value {
	if len(v.Atoms.Bufs) >= MaxStrings {
		v.stringsFull()
	}
	if v.HeapMeter != nil {
		v.chargeConcat(parts)
	}
	return StrValue(v.Atoms.Concat(parts))
}

// chargeConcat charges the heap meter with the bytes a concatenation copies.
func (v *Vm) chargeConcat(parts []StrID) {
	total := 0
	for _, p := range parts {
		total += v.Atoms.ByteLen(p)
	}
	kept := 0
	if len(parts) > 0 && v.Atoms.AppendsInPlace(parts[0]) {
		kept = v.Atoms.ByteLen(parts[0])
	}
	v.chargeHeap(2 * uint64(total-kept))
}

// StrVal allocates a string value with text s.
func (v *Vm) StrVal(s string) Value {
	return v.StringVal(s)
}

// StringVal allocates a string value with text s, charging the heap meter.
func (v *Vm) StringVal(s string) Value {
	if len(v.Atoms.Bufs) >= MaxStrings {
		v.stringsFull()
	}
	v.chargeHeap(2 * uint64(len(s)))
	return StrValue(v.Atoms.Alloc(s))
}

// StringOfStr allocates a string value copying borrowed text s.
func (v *Vm) StringOfStr(s string) Value {
	return v.StringVal(s)
}

// StaticStr returns the interned string for a fixed text without allocating a new buffer each time.
func (v *Vm) StaticStr(s string) Value {
	a := v.Atoms.Intern(s)
	return StrValue(v.Atoms.AtomStr(a))
}

// Text returns the text of string id.
func (v *Vm) Text(id StrID) string {
	return v.Atoms.Get(id)
}

// AtomVal returns the string value of atom a.
func (v *Vm) AtomVal(a Atom) Value {
	return StrValue(v.Atoms.AtomStr(a))
}

// ---------- equality ----------

// StrictEq implements ECMAScript strict equality (===).
func (v *Vm) StrictEq(a, b Value) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case KindNum:
		return a.Num == b.Num
	case KindStr:
		return a.Str == b.Str || v.Atoms.Get(a.Str) == v.Atoms.Get(b.Str)
	case KindObj:
		return a.Obj == b.Obj
	case KindBig:
		// VM BigInts are interned, so equal values share one object; host
		// BigInts carry their value and are compared numerically.
		if a.Big == nil && b.Big == nil && a.Obj == b.Obj {
			return true
		}
		// Inline, interned, and host BigInts of equal value may differ in
		// representation, so fall back to comparing their values.
		return v.BigOf(a).Cmp(v.BigOf(b)) == 0
	case KindBool:
		return a.Bool == b.Bool
	case KindUndef, KindNull:
		return true
	case KindSym:
		return a.Sym == b.Sym
	default:
		return false
	}
}

// SameValue implements ECMAScript SameValue (Object.is).
func (v *Vm) SameValue(a, b Value) bool {
	if a.Kind == KindNum && b.Kind == KindNum {
		x, y := a.Num, b.Num
		return (math.IsNaN(x) && math.IsNaN(y)) || (x == y && math.Signbit(x) == math.Signbit(y))
	}
	return v.StrictEq(a, b)
}

// SameValueZero implements ECMAScript SameValueZero, which treats +0 and -0 as equal.
func (v *Vm) SameValueZero(a, b Value) bool {
	if a.Kind == KindNum && b.Kind == KindNum {
		return a.Num == b.Num || (math.IsNaN(a.Num) && math.IsNaN(b.Num))
	}
	return v.StrictEq(a, b)
}

// ---------- errors ----------

// MakeError creates an error object inheriting from proto with message msg.
func (v *Vm) MakeError(proto Id, msg string) Value {
	id := v.Alloc(NewObj(proto, ObjError))
	text := v.StrVal(msg)
	v.Heap.Get(id).Props.PushNew(v.Names.Message, text, PropHidden)
	v.addStack(id, msg)
	return ObjValue(id)
}

// addStack gives error id its stack property: its name and message.
func (v *Vm) addStack(id Id, msg string) {
	name := "Error"
	if n := v.getObjProp(id, v.Names.Name); n.Kind == KindStr {
		name = v.Atoms.Get(n.Str)
	}
	stack := name
	if msg != "" {
		stack = name + ": " + msg
	}
	sv := v.StrVal(stack)
	v.Heap.Get(id).Props.PushNew(v.Names.Stack, sv, PropHidden)
}

// Failure creates an interpreter failure: a program error that also records its diagnostic kind.
func (v *Vm) Failure(proto Id, msg string, kind DiagnosticKind) Value {
	e := v.MakeError(proto, msg)
	if e.Kind == KindObj {
		v.Heap.Get(e.Obj).Failure = &Failure{Kind: kind, Message: msg}
	}
	return e
}

// Error creates an Error failure.
func (v *Vm) Error(msg string) Value {
	return v.Failure(v.Realm.ErrorProto, msg, DiagnosticExecutionFailure)
}

// TypeError creates a TypeError failure.
func (v *Vm) TypeError(msg string) Value {
	return v.Failure(v.Realm.TypeErrorProto, msg, DiagnosticExecutionFailure)
}

// InvalidData creates a TypeError that reports an invalid data value.
func (v *Vm) InvalidData(msg string) Value {
	return v.Failure(v.Realm.TypeErrorProto, msg, DiagnosticInvalidDataValue)
}

// RangeError creates a RangeError failure.
func (v *Vm) RangeError(msg string) Value {
	return v.Failure(v.Realm.RangeErrorProto, msg, DiagnosticExecutionFailure)
}

// ReferenceError creates a ReferenceError failure.
func (v *Vm) ReferenceError(msg string) Value {
	return v.Failure(v.Realm.ReferenceErrorProto, msg, DiagnosticExecutionFailure)
}

// SyntaxError creates a SyntaxError failure.
func (v *Vm) SyntaxError(msg string) Value {
	return v.Failure(v.Realm.SyntaxErrorProto, msg, DiagnosticExecutionFailure)
}

// ---------- fuel and limits ----------

// Interrupt signals the VM from any goroutine to abort execution at the next
// loop back-edge or function call.
func (v *Vm) Interrupt() {
	v.interrupted.Store(true)
}

// ClearInterrupt resets any pending interrupt signal before a new evaluation.
func (v *Vm) ClearInterrupt() {
	v.interrupted.Store(false)
}

// IsInterrupted reports whether an interrupt signal is currently pending.
func (v *Vm) IsInterrupted() bool {
	return v.interrupted.Load()
}

// tick charges one step: a back-edge, a function call, or a job.
func (v *Vm) tick() Res {
	if v.interrupted.Load() {
		return ErrRes(v.Failure(v.Realm.ErrorProto, "Execution interrupted.", DiagnosticExecutionFailure))
	}
	v.budget--
	if v.budget <= 0 {
		return v.budgetOut(true)
	}
	return Ok(UndefValue())
}

// spend charges n units of fuel where the clock is not checked.
func (v *Vm) spend(n int32) {
	v.budget -= n
	v.Host.Meter.Fuel += n
	if v.budget <= 0 {
		v.budgetOut(false)
	}
}

// budgetOut settles a spent budget: enforces the step cap, hands over to the host,
// checks the heap and, when check is set and fuel ran out, the clock.
func (v *Vm) budgetOut(check bool) Res {
	if v.interrupted.Load() {
		return ErrRes(v.Failure(v.Realm.ErrorProto, "Execution interrupted.", DiagnosticExecutionFailure))
	}
	spent := v.budgetStart - v.budget
	v.settleBudget()
	if cap := v.Limits.MaxSteps; cap != nil && v.Host.Meter.Steps > *cap {
		v.stepExceeded(*cap)
		return ErrRes(UndefValue())
	}
	if v.Host.Meter.Handover <= 0 {
		v.Host.Meter.Handover = HandoverFuel
		v.handover()
	}
	if v.HeapMeter != nil {
		v.heapPoint(uint64(max(spent, 0)))
	}
	r := Ok(UndefValue())
	if check && v.Host.Meter.Fuel <= 0 {
		v.Host.Meter.Fuel = Fuel
		v.checkpoint()
		r = v.CheckTime()
	}
	v.rebudget()
	return r
}

// settleBudget charges what was spent since the budget was set to the meter's counters.
func (v *Vm) settleBudget() {
	used := v.budgetStart - v.budget
	v.Host.Meter.Handover -= used
	v.Host.Meter.Fuel -= used
	if v.Limits.MaxSteps != nil && used > 0 {
		v.Host.Meter.Steps = satAdd(v.Host.Meter.Steps, uint64(used))
	}
	v.budgetStart = v.budget
}

// rebudget sets the budget to the nearer of the handover and fuel checks, capped by remaining steps.
func (v *Vm) rebudget() {
	b := max(min(v.Host.Meter.Handover, v.Host.Meter.Fuel), 1)
	if cap := v.Limits.MaxSteps; cap != nil {
		left := uint64(0)
		if *cap > v.Host.Meter.Steps {
			left = *cap - v.Host.Meter.Steps
		}
		lim := int32(math.MaxInt32)
		if left < uint64(math.MaxInt32) {
			lim = int32(left)
		}
		b = min(b, max(lim, 1))
	}
	v.budget = b
	v.budgetStart = b
}

// stepExceeded records the step-cap fatal error, keeping any earlier one.
func (v *Vm) stepExceeded(cap uint64) {
	if v.Fatal == nil {
		v.Fatal = &FatalError{
			Kind:    DiagnosticStepExceeded,
			Message: fmt.Sprintf("The program ran more than %d steps.", cap),
		}
	}
}

// startStepBudget restarts step counting from now for a new call.
func (v *Vm) startStepBudget() {
	if v.Limits.MaxSteps == nil {
		return
	}
	v.settleBudget()
	v.Host.Meter.Steps = 0
	v.rebudget()
}

// stepsUsed returns the steps spent so far, including the current unsettled batch.
func (v *Vm) stepsUsed() uint64 {
	pending := max(v.budgetStart-v.budget, 0)
	return satAdd(v.Host.Meter.Steps, uint64(pending))
}

// satAdd adds two uint64 values, saturating at the maximum.
func satAdd(a, b uint64) uint64 {
	if a > math.MaxUint64-b {
		return math.MaxUint64
	}
	return a + b
}

// heapPoint checks the heap meter's debt against its limit.
func (v *Vm) heapPoint(_ uint64) {
	m := v.HeapMeter
	if m != nil && m.Limit > 0 && m.Debt > m.Limit {
		v.OutOfMemory()
	}
}

// handover starts any host calls the program has queued.
func (v *Vm) handover() {
	if len(v.Host.Queued) > 0 {
		v.launchQueued()
	}
}

// launchQueued hands queued host calls to the host, unless the run has failed.
func (v *Vm) launchQueued() {
	if v.Fatal != nil {
		return
	}
	if v.HeapMeter != nil {
		v.heapPoint(0)
		if v.Fatal != nil {
			return
		}
	}
	if v.Host.OnLaunch != nil {
		v.Host.OnLaunch(v)
	}
}

// StartHandoverFuel fills the handover fuel as a program starts.
func (v *Vm) StartHandoverFuel() {
	v.settleBudget()
	v.Host.Meter.Handover = HandoverFuel + 1
	v.rebudget()
}

// HandlersRef returns the active exception handlers, innermost last.
func (v *Vm) HandlersRef() []Handler {
	return v.handlers
}

// HandlersMut returns a pointer to the exception handler stack for modification.
func (v *Vm) HandlersMut() *[]Handler {
	return &v.handlers
}

// TemplateObjsRef returns each template site's strings array, or NoID if not yet made.
func (v *Vm) TemplateObjsRef() []Id {
	return v.templateObjs
}

// TemplateObjsMut returns a pointer to the template strings cache for modification.
func (v *Vm) TemplateObjsMut() *[]Id {
	return &v.templateObjs
}

// checkpoint notes a suspend request, or a round trip that is due, every few steps.
func (v *Vm) checkpoint() {
	if v.RoundtripEvery > 0 {
		v.Host.Meter.Fuel = int32(v.RoundtripEvery)
		v.wantSuspend()
	}
	if v.Host.SuspendReq {
		v.wantSuspend()
	}
}

// StartRoundtrip starts counting steps for the round-trip test mode, suspending every every steps.
func (v *Vm) StartRoundtrip(every uint32) {
	v.RoundtripEvery = every
	v.settleBudget()
	v.Host.Meter.Fuel = int32(every)
	v.rebudget()
}

// CheckTime fails the run if it has a fatal error, exceeded its timeout, or ran too long without awaiting.
func (v *Vm) CheckTime() Res {
	if v.Fatal != nil {
		return ErrRes(UndefValue())
	}
	if ms := v.Limits.TimeoutMS; ms != nil && uint64(time.Since(v.Start).Milliseconds()) >= *ms {
		v.Fatal = &FatalError{
			Kind:    DiagnosticTimeoutExceeded,
			Message: fmt.Sprintf("Execution timed out after %dms.", *ms),
		}
		return ErrRes(UndefValue())
	}
	if v.Slice != nil && v.sliceOver() {
		var ms uint64
		if v.Limits.SliceMS != nil {
			ms = *v.Limits.SliceMS
		}
		v.Fatal = &FatalError{
			Kind:    DiagnosticSliceExceeded,
			Message: fmt.Sprintf("The program ran longer than %dms without awaiting.", ms),
		}
		return ErrRes(UndefValue())
	}
	return Ok(UndefValue())
}

// sliceOver reports whether the stretch in progress exceeds Limits.SliceMS.
func (v *Vm) sliceOver() bool {
	ms := v.Limits.SliceMS
	s := v.Slice
	if ms == nil || s == nil || s.Paused {
		return false
	}
	return s.Elapsed+time.Since(s.Start) >= time.Duration(*ms)*time.Millisecond
}

// sliceRestart starts a new stretch: the run starts, or an awaited host call delivers its outcome.
func (v *Vm) sliceRestart() {
	if v.Limits.SliceMS == nil {
		return
	}
	if v.Slice == nil {
		v.Slice = &SliceState{}
	}
	*v.Slice = SliceState{Start: time.Now()}
}

// slicePause ends the stretch in progress as the run stops to wait on the host.
func (v *Vm) slicePause() {
	if v.Slice != nil {
		v.Slice.Paused = true
	}
}

// ---------- stack ----------

// push pushes val onto the operand stack.
func (v *Vm) push(val Value) {
	v.Stack = append(v.Stack, val)
}

// pop removes and returns the top of the operand stack, or undefined if empty.
func (v *Vm) pop() Value {
	n := len(v.Stack)
	if n == 0 {
		return UndefValue()
	}
	val := v.Stack[n-1]
	v.Stack = v.Stack[:n-1]
	return val
}

// top returns the top of the operand stack without removing it, or undefined if empty.
func (v *Vm) top() Value {
	n := len(v.Stack)
	if n == 0 {
		return UndefValue()
	}
	return v.Stack[n-1]
}

// ---------- properties ----------

// reshape gives obj a fresh nonzero shape after its property layout changed, invalidating inline caches.
func (v *Vm) reshape(obj *Obj) {
	v.Heap.Shape++
	if v.Heap.Shape == 0 {
		v.Heap.Shape = 1
	}
	obj.Shape = v.Heap.Shape
}

// arrayIndex parses s as a canonical array index.
func arrayIndex(s string) (int, bool) {
	if s == "" || len(s) > 10 || (len(s) > 1 && s[0] == '0') {
		return 0, false
	}
	n, err := strconv.ParseUint(s, 10, 32)
	if err != nil || n == math.MaxUint32 {
		return 0, false
	}
	return int(n), true
}

// getProp reads key from object id along its prototype chain, calling a getter with receiver.
func (v *Vm) getProp(id Id, key Atom, receiver Value) Res {
	for cur := id; cur != NoID && int(cur) < v.Heap.Len(); {
		obj := v.Heap.Get(cur)
		if obj.Kind == ObjArray {
			if key == v.Names.Length {
				return Ok(NumValue(float64(len(obj.Items))))
			}
			if idx, ok := arrayIndex(v.Atoms.Text(key)); ok && idx < len(obj.Items) {
				return Ok(obj.Items[idx])
			}
		}
		if p, ok := obj.Props.Get(key); ok {
			if p.Getter != nil {
				return v.Call(*p.Getter, receiver, nil)
			}
			if p.Setter != nil {
				return Ok(UndefValue())
			}
			return Ok(p.Value)
		}
		cur = obj.Proto
	}
	return Ok(UndefValue())
}

// getObjProp reads key from object id; a throwing getter reads as undefined.
func (v *Vm) getObjProp(id Id, key Atom) Value {
	r := v.getProp(id, key, ObjValue(id))
	if r.IsErr {
		return UndefValue()
	}
	return r.Value
}

// setProp writes key on object id: an own data property, an inherited setter, or a new own property.
func (v *Vm) setProp(id Id, key Atom, val Value) Res {
	obj := v.Heap.Get(id)

	// Arrays keep their elements and length out of the property table.
	if obj.Kind == ObjArray {
		if key == v.Names.Length {
			return v.setArrayLength(id, val)
		}
		if idx, ok := arrayIndex(v.Atoms.Text(key)); ok && idx < MaxArrayItems {
			for len(obj.Items) < idx {
				obj.Items = append(obj.Items, UndefValue())
			}
			if idx == len(obj.Items) {
				obj.Items = append(obj.Items, val)
			} else {
				obj.Items[idx] = val
			}
			return Ok(val)
		}
	}

	// An own property: call its setter or overwrite a writable value.
	if p, ok := obj.Props.Get(key); ok {
		if p.Getter != nil || p.Setter != nil {
			if p.Setter != nil {
				if r := v.Call(*p.Setter, ObjValue(id), []Value{val}); r.IsErr {
					return r
				}
			}
			return Ok(val)
		}
		if p.Flags&PropWritable != 0 {
			p.Value = val
		}
		return Ok(val)
	}

	// An inherited accessor or read-only property governs the write.
	for cur := obj.Proto; cur != NoID && int(cur) < v.Heap.Len(); cur = v.Heap.Get(cur).Proto {
		p, ok := v.Heap.Get(cur).Props.Get(key)
		if !ok {
			continue
		}
		if p.Setter != nil {
			setter := *p.Setter
			if r := v.Call(setter, ObjValue(id), []Value{val}); r.IsErr {
				return r
			}
			return Ok(val)
		}
		if p.Getter != nil || p.Flags&PropWritable == 0 {
			return Ok(val)
		}
		break
	}

	// Add a new own property and change the object's shape.
	obj = v.Heap.Get(id)
	obj.Props.PushNew(key, val, PropDefault)
	v.reshape(obj)
	return Ok(val)
}

// setObjProp writes key on object id, ignoring a throwing setter's error.
func (v *Vm) setObjProp(id Id, key Atom, val Value) {
	v.setProp(id, key, val)
}

// setArrayLength truncates or extends array id to the length val.
func (v *Vm) setArrayLength(id Id, val Value) Res {
	n, errVal := v.toNumber(val)
	if errVal != nil {
		return ErrRes(*errVal)
	}
	if n < 0 || n != math.Trunc(n) || n >= 4_294_967_296.0 {
		return ErrRes(v.RangeError("Invalid array length"))
	}
	length := int(n)
	if length > MaxArrayItems {
		return ErrRes(v.RangeError("Invalid array length"))
	}
	obj := v.Heap.Get(id)
	if length <= len(obj.Items) {
		obj.Items = obj.Items[:length]
	} else {
		for len(obj.Items) < length {
			obj.Items = append(obj.Items, UndefValue())
		}
	}
	return Ok(val)
}

// deleteObjProp deletes own property key of object id, returning whether deletion succeeded.
func (v *Vm) deleteObjProp(id Id, key Atom) bool {
	obj := v.Heap.Get(id)
	if _, ok := obj.Props.Get(key); !ok {
		return true
	}
	if !obj.Props.Delete(key) {
		return false
	}
	v.reshape(obj)
	return true
}
