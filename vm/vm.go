package vm

import (
	"encoding/binary"
	"math"
	"math/big"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"
	"unsafe"
)

// NativeFn is the signature of a built-in function: it receives the VM, the receiver,
// the arguments, and the Id of the function object being called.
type NativeFn func(v *Vm, this Value, args []Value, callee Id) Res

// Execution limits and fuel accounting constants.
const (
	// MaxDepth bounds the program call stack. Like psychoscript, a closure
	// call is refused once the program frames already running exceed it;
	// native frames do not count.
	MaxDepth = 10_000
	// DefaultValueDepth bounds the nesting of a value that crosses the host
	// boundary or a plain JSON walk, psychoscript's DEFAULT_VALUE_DEPTH.
	DefaultValueDepth = 256
	// WalkDepth bounds the nesting of a general walk, one that runs program
	// code or meets shared references: psychoscript's walk_depth, the larger
	// of the value depth and its WALK_DEPTH of 100.
	WalkDepth = max(DefaultValueDepth, 100)
	// DefaultMaxObjects is the live object cap when Limits.MaxObjects is nil,
	// psychoscript's DEFAULT_MAX_OBJECTS.
	DefaultMaxObjects = 2_000_000
	// DefaultMaxStrings is the live string cap when Limits.MaxStrings is nil,
	// psychoscript's DEFAULT_MAX_STRINGS.
	DefaultMaxStrings = 4_000_000
	// LimitCeiling is the largest live object, live string or array length
	// cap a Limits may set, psychoscript's LIMIT_CEILING.
	LimitCeiling = math.MaxUint32 - 65_536
	// MaxNativeDepth bounds nested native-to-bytecode re-entry, which runs
	// on the Go stack. It mirrors psychoscript's cap of three times MaxDepth
	// frames in all, so program depth rather than this bound stops a
	// recursion through natives.
	MaxNativeDepth = 3 * MaxDepth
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
	// ReqNext is a next request.
	ReqNext uint8 = 0
	// ReqThrow is a throw request.
	ReqThrow uint8 = 1
	// ReqReturn is a return request.
	ReqReturn uint8 = 2
)

// DefaultMaxArrayLength is the array length cap when Limits.MaxArrayLength is nil, psychoscript's
// DEFAULT_MAX_ARRAY_LENGTH. The cap bounds the length any array may take: a dense index write, a length
// assignment, the Array constructor, and JSON.parse all fail with RangeError "Invalid array length" past
// it. It also bounds strings split into arrays, byte arrays and Buffers.
const DefaultMaxArrayLength = 10_000_000

// limitCaps holds the live object, live string and array length caps a
// run's Limits resolve to (applyCaps), read on the allocation paths.
type limitCaps struct {
	objects, strings, arrayLen int
}

// applyCaps resolves v.Limits' caps, the defaults where it sets none, each
// held to 1 through LimitCeiling as psychoscript's Gc::apply_caps holds them.
func (v *Vm) applyCaps() {
	// Each unset cap takes its default; a set one is clamped into range.
	capOf := func(set *uint64, def int) int {
		if set == nil {
			return def
		}
		return int(min(max(*set, 1), LimitCeiling))
	}
	v.caps = limitCaps{
		objects:  capOf(v.Limits.MaxObjects, DefaultMaxObjects),
		strings:  capOf(v.Limits.MaxStrings, DefaultMaxStrings),
		arrayLen: capOf(v.Limits.MaxArrayLength, DefaultMaxArrayLength),
	}
}

// MaxArrayLength is the longest array this run may make or grow
// (Limits.MaxArrayLength, or DefaultMaxArrayLength).
func (v *Vm) MaxArrayLength() int {
	return v.caps.arrayLen
}

// elementBytes approximates the heap cost of one array element for the heap meter.
const elementBytes uint64 = 16

// stringBytes is what one string the run makes counts toward the heap
// meter before its text, psychoscript's STRING_BYTES (heap.rs 52).
const stringBytes uint64 = 16

// propertyBytes and entryBytes are what one own property and one Map or
// Set entry count in the heap meter's measure, psychoscript's
// PROPERTY_BYTES and ENTRY_BYTES (heap.rs 45).
const (
	propertyBytes uint64 = 32
	entryBytes    uint64 = 32
)

// objectBytes is what one object the run makes counts toward the heap
// meter before its properties and elements, psychoscript's OBJECT_BYTES
// (heap.rs), which its meter adds for each new object (heap.rs 365).
const objectBytes uint64 = 64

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
	// FrameKindSetter is a setter an assignment runs in the loop: its return
	// is dropped, since the assignment's value, if kept, lies below it.
	FrameKindSetter
	// FrameKindAsyncFresh is an async function activation that has not
	// awaited yet. It holds no coroutine and no promise: its first await
	// takes both and turns the frame into FrameKindAsync, and a return or
	// throw before that settles a new promise as the call's result.
	FrameKindAsyncFresh
	// FrameKindConstruct is a class constructor new runs in the loop: its
	// return gives the object the body returned, or else the instance in
	// its this slot (constructed).
	FrameKindConstruct
	// FrameKindSuper is a class parent super() runs in the loop: its return
	// gives the instance as FrameKindConstruct's does, and its caller, the
	// derived constructor, binds it as this (returnOp, superDone).
	FrameKindSuper
	// FrameKindLoopNext is a for-of loop's own next method run in the loop
	// (nextLoopStep): its return steps the loop below it (loopNextDone),
	// and a throw clears the loop's record, as a failed step does.
	FrameKindLoopNext
)

// ResumeKind discriminates how a resumed generator reports back to its resumer.
type ResumeKind uint8

const (
	// ResumeIter hands values to the iteration instruction the resumer stopped at.
	ResumeIter ResumeKind = iota
	// ResumeCollect appends each yielded value to an array and keeps running.
	ResumeCollect
	// ResumeResult wraps values as iterator result objects for a direct next() call.
	ResumeResult
	// ResumeNative hands values to the native frame that resumed the generator.
	ResumeNative
	// ResumeLoop hands values to the for-of back edge, an OpIterNext with
	// IterNextLoop, in the frame below the generator's, which the run loop
	// entered it from without a nested Run: a yield pushes the value there
	// and jumps to the loop body, and a return or throw clears the loop's
	// record.
	ResumeLoop
	// ResumeDelegate hands values to the yield* delegation in the frame
	// below the generator's, which its OpDelegateCall entered without a
	// nested Run: a yield pushes the value there and goes on to the
	// delegation's OpYieldStar, a return pushes it and takes the
	// delegation's exit, and a throw unwinds into that frame.
	ResumeDelegate
)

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
	// ReactionCleanup runs the cleanup callback of FinalizationRegistry Target.
	ReactionCleanup
)

// JobKind discriminates the variants of Job.
type JobKind uint8

const (
	// JobReaction runs a Reaction with a settled Outcome.
	JobReaction JobKind = iota
	// JobThenable calls Then on Thenable to resolve Promise.
	JobThenable
)

// Vm is the stack machine: heap, strings, operand stack, frames, and the microtask driver.
type Vm struct {
	// Heap is the object heap.
	Heap Heap
	// Cells is the captured variable cells, shared by closures through their
	// upvalue indexes.
	Cells []Slot
	// freeCells is the cells the last collection's sweep found unreached,
	// reset, lowest index last so newCell reuses low cells first. Only a
	// sweep adds to it, and each sweep rebuilds it whole.
	freeCells []uint32
	// Atoms is the string and atom table.
	Atoms Strings
	// Stack is the operand stack.
	Stack []Slot
	// Frames is the call stack, innermost last.
	Frames      []*Frame
	spareFrames []*Frame
	// spareSaved pools retired SavedFrame records and their stack slices.
	spareSaved []*SavedFrame
	// lineStarts caches the line start offsets of each program text a stack
	// line has located an offset in (see lineStartsOf).
	lineStarts map[*string][]uint32
	// lastLineCol is the last offset lineCol located, as a loop that throws
	// from one site locates it each time.
	lastLineCol lineColEntry
	// handlers is the exception handlers of all frames, innermost last.
	handlers []Handler
	// pendingExit and pendingThrow carry an instruction handler's exit or
	// thrown value to runFrames (see execStatus), and runFrames' own result
	// to its caller, which takes it with takeExit or takeThrow. Each reader
	// clears the field so a finished run retains nothing.
	pendingExit  Exit
	pendingThrow Value
	// getterRead is the native getter a property read is running, while it
	// runs, so a built-in accessor can tell a read from a call of its
	// getter (see AccessorIncompatible); NoID otherwise.
	getterRead Id
	// superRead is set while getSuper's read looks for key from superReadBase,
	// the home object's prototype, and the first readGetter clears it before
	// any program code runs: a built-in getter that cannot answer the key
	// then describes superReadBase, as psychoscript's get_super passes the
	// prototype to accessor_error (classes.rs 373-374).
	superRead     bool
	superReadBase Id
	// argSlab is the block that nativeArgs cuts native call argument
	// slices from (see nativeArgs).
	argSlab slab[Value]

	// Realm is the intrinsic prototype ids.
	Realm Realm
	// RegExpFactory builds a RegExp object for a literal or the constructor.
	// The RegExp built-in owns the pattern engine and sets it at install; a
	// VM without it rejects every regular expression.
	RegExpFactory func(v *Vm, pattern, flags string) (Value, error)
	// RegExpRestore recompiles a snapshotted RegExp payload during RestoreSnapshot.
	RegExpRestore func(pattern, flags string, lastIndex float64) (any, error)
	// hostRestorers maps each HostSnapshot.Kind to its restorer function.
	hostRestorers map[string]HostRestorer
	// TypedGet reads in-range element idx of typed array id. The bytes
	// built-in owns the element codec and sets it at install; see
	// typed-elements.go.
	TypedGet func(v *Vm, id Id, idx int) Value
	// TypedSet converts val to typed array id's element type and writes
	// element idx, writing nothing out of range. The bytes built-in sets it
	// at install.
	TypedSet func(v *Vm, id Id, idx int, val Value) error
	// BuiltinText converts val to text without calling program code, as
	// psychoscript's builtin_string. The bytes built-in owns the conversion
	// and sets it at install; a VM without it gives objects "[object Tag]".
	BuiltinText func(v *Vm, val Value) (string, error)
	// Console holds per-VM console state owned by builtins/console. It is not
	// cloned from a template or serialized in snapshots.
	Console any
	// Modules holds per-VM module loader state owned by engine. It is not
	// cloned from a template or serialized in snapshots.
	Modules any
	// Names is the atoms of the property names the VM reads directly.
	Names Names
	// Globals is the global variable slots. A slot may name a closure cell in
	// place of its value; see readGlobal.
	Globals []Value
	// GlobalNames is the name of each global slot.
	GlobalNames []Atom
	// GlobalMap is the globals defined by name rather than by slot. Read one
	// with LookupGlobal, since it may name a closure cell too.
	GlobalMap map[Atom]Value
	// GlobalObj is the optional globalThis object backed by the global scope
	// when DefineGlobalThis is enabled; NoID when unset.
	GlobalObj Id
	// globalAt remembers where in GlobalObj's list each global slot's property
	// was last found; see globalProp.
	globalAt []int32
	// proxied reports that the run made a Proxy, so a prototype chain may
	// hold one; see proxyOnChain.
	proxied bool
	// Consts is the constant pool.
	Consts []Value
	// Protos is the function prototypes.
	Protos    []*FuncProto
	templates []TemplateSite
	// templateObjs is each tagged template site's strings array once made, or NoID.
	templateObjs []Id

	// Jobs is the queue of pending microtask jobs.
	Jobs JobQueue
	// Inbox is the settled host promise results waiting to be delivered.
	Inbox []InboxEntry
	// Coroutines is the async function coroutines, indexed by their slot.
	Coroutines     []Coroutine
	freeCoroutines []uint32
	// Logs is the console lines written so far.
	Logs []string

	// Host is the host the VM runs on.
	Host RunHost
	// Limits is the execution limits of the run.
	Limits Limits
	// Start is when the current run started.
	Start time.Time
	// budget is the steps left before budgetOut; budgetStart is what it was set to.
	budget      int32
	budgetStart int32

	// DateClock is the run's clock for Date, or nil for the host's clock and
	// zone. Set it before the program runs.
	DateClock DateClock

	// cpu counts the run's thread CPU time under Limits.Clock ClockThreadCPU.
	cpu cpuClock

	// Fatal is the error that, once set, ends the run at its next check.
	Fatal *FatalError
	// Outcome is the program's result once it has settled.
	Outcome *Res

	// fastOut receives a fast native's result when callNativeData runs it
	// outside a call instruction, which has no operand slot to hand it. A
	// FastFn calls no other function, so no nested call writes it before
	// callNativeData reads it back; a local would move to the heap, since
	// the call through the function value takes its address.
	fastOut Value

	nativeDepth int
	runDepth    uint32
	// entriesSpare is the item storage of the last entries record to
	// finish, kept for the next one to fill (releaseEntries). Its values
	// are stale and never read; collect drops it and a clone starts
	// without one.
	entriesSpare []Value
	// reads is the memo of program getters a native call has read, as
	// psychoscript's per call reads table; see getterReads.
	reads getterReads
	// closureRuns counts closures run to completion from native code, so a
	// caller can tell whether a conversion called the program.
	closureRuns uint64
	// inlineConvert is set while an operator's ToPrimitive runs inline, as
	// psychoscript runs one that calls no program method (operand_calls
	// false): its convert_ok is false there, so a built-in the conversion
	// calls cannot read a program getter ahead and fails instead (see
	// ConvertRead). Program code the conversion reaches clears it again
	// (runClosure), as a native that code calls runs with convert_ok.
	inlineConvert bool
	// walk is the array-iteration protector's state (arraysWalked). It
	// becomes walkCleared for the rest of the run once a program writes
	// Array.prototype[Symbol.iterator] or the built-in iterators' next
	// (guard), so a restored original does not walk arrays again.
	walk walkState
	// walkAt holds the positions in Array.prototype's and the iterator
	// prototype's property lists where arraysWalked last found
	// Symbol.iterator and next (protoSlot), read while walk is walkSlow.
	walkAt [2]int32

	// keyAt is the position after the property keyLeaf last found, in
	// whatever object it read; keyLeaf tries it first and checks its key,
	// so any value is safe.
	keyAt int32
	// enumKeys is the own enumerable string keys forInKeys last listed for
	// an ordinary object with a nonzero shape. A shape fixes them: shared
	// shapes grow only by PropDefault keys (setProp, defineLiteral, record,
	// newLiteral), and every write that changes a property's attributes
	// reshapes (defineOwn, DefineGetter, defineAccessorHalf,
	// DefineOwnProperty, a literal's repeated key). Each for-in record that
	// listed the shape shares the keys and only reads them. collect and
	// RestoreSnapshot clear it, since either can renumber strings.
	enumKeys enumCache
	// forInSpare is a spent for-in record array the next for-in reuses, or
	// NoID. Only the record's own slot ever held it, and a loop that ran it
	// to the end cleared that slot (iterHotEnd), so nothing else refers to
	// it. collect clears it before marking, so an unused spare is freed,
	// and RestoreSnapshot clears it with the heap it named.
	forInSpare Id
	// indexAccessors is set for the rest of the run once any object gains an
	// accessor property whose key is an array index (noteAccessor). Until
	// then no prototype can hold a setter for an array element, so the
	// element write fast path fills holes and appends without walking the
	// chain.
	indexAccessors bool
	// accessorKeys has bit k set for the rest of the run once any object
	// gains an accessor property whose key is atom k (noteAccessor). While
	// key's bit is clear no prototype holds an accessor named key, so
	// chainAccessor would find none and an add skips the chain walk.
	accessorKeys []uint64
	// CharStrs is the shared one character strings for the ASCII range, at
	// consecutive ids from CharStrs[0], so two distinct ids in that run hold
	// distinct text (StrictEq).
	CharStrs []StrID
	// CharVals holds CharStrs as string Values, for a function returning one
	// to copy whole. A Value built from a StrID is written as a kind byte and
	// a 4 byte id, which a caller's 16 byte load of the result cannot forward
	// from, while a copy out of this table is one 16 byte store.
	CharVals []Value
	// elemRead holds the typed array element arrayElem last decoded, which
	// its caller copies before the next read.
	elemRead Value
	// Rng is the state of the random number generator.
	Rng uint64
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

	// bigints interns heap BigInt objects, every one wider than an int64, by
	// bigKey. It holds them weakly: the mark does not reach through it, and
	// dropDeadInterns prunes it before the sweep.
	bigints map[string]Id
	// bigKeyBuf is the buffer bigKey builds each lookup's key in.
	bigKeyBuf []byte
	// HeapMeter tracks allocation against Limits.MaxHeapBytes, if set.
	HeapMeter *HeapMeter
	// caps are the object, string and array length caps Limits resolve to.
	caps limitCaps
	// Slice tracks the stretch in progress under Limits.SliceMS, if set.
	Slice *SliceState

	// driveUntil holds the promise each drive or RunJobsUntil in progress
	// waits on, innermost last, so a collection keeps it while the loop
	// holds it only in a Go local.
	driveUntil []Id
	// held is the values native code keeps in Go locals while it calls the
	// program, such as the array a map callback fills, so the measure counts
	// them as psychoscript counts a native frame's slots; see Hold.
	held []Value
	// gc is the collector's request, safe depth and record.
	gc gcState
	// extraRoots is each root source AddRoots registered.
	extraRoots []func(visit func(Value))
}

// AddRoots registers a root source: roots passes to visit every Value the
// embedding holds outside the VM, such as module namespaces and host calls
// in flight. The collector treats each as a root; a value the embedding
// keeps and does not pass to visit may be freed and its slot reused.
func (v *Vm) AddRoots(roots func(visit func(Value))) {
	v.extraRoots = append(v.extraRoots, roots)
}

// Hold roots val until Release is called with the returned mark, so a
// heap measure or collection during a callback the native makes counts and
// keeps it. Calls nest: Release(mark) drops val and everything held after.
func (v *Vm) Hold(val Value) int {
	// Append to the held stack and return the depth before.
	n := len(v.held)
	v.held = append(v.held, val)
	return n
}

// SetHeld replaces the value Hold returned mark for, as a native's
// accumulator changes between the program calls it makes.
func (v *Vm) SetHeld(mark int, val Value) { v.held[mark] = val }

// Release drops every value held since Hold returned mark.
func (v *Vm) Release(mark int) {
	// Clear the dropped entries so the backing array names nothing stale.
	clear(v.held[mark:])
	v.held = v.held[:mark]
}

// New creates a VM with the given host, limits, and string table, interning its
// well-known names and creating its intrinsic prototypes.
func New(host RunHost, limits Limits, atoms Strings) *Vm {
	// Intern the well-known property names the VM reads directly.
	if atoms.Interned == nil {
		atoms.Interned = make(map[string]Atom)
	}
	if len(atoms.AtomStrs) == 0 {
		atoms.reserveSymbols()
	}
	names := Names{
		Length:       atoms.Intern("length"),
		Name:         atoms.Intern("name"),
		Prototype:    atoms.Intern("prototype"),
		Constructor:  atoms.Intern("constructor"),
		Message:      atoms.Intern("message"),
		Next:         atoms.Intern("next"),
		Done:         atoms.Intern("done"),
		Value:        atoms.Intern("value"),
		Then:         atoms.Intern("then"),
		ToString:     atoms.Intern("toString"),
		ValueOf:      atoms.Intern("valueOf"),
		Join:         atoms.Intern("join"),
		ToJSON:       atoms.Intern("toJSON"),
		Size:         atoms.Intern("size"),
		Return:       atoms.Intern("return"),
		Cause:        atoms.Intern("cause"),
		Stack:        atoms.Intern("stack"),
		Status:       atoms.Intern("status"),
		Reason:       atoms.Intern("reason"),
		Errors:       atoms.Intern("errors"),
		ByteLength:   atoms.Intern("byteLength"),
		ByteOffset:   atoms.Intern("byteOffset"),
		Buffer:       atoms.Intern("buffer"),
		Index:        atoms.Intern("index"),
		Input:        atoms.Intern("input"),
		Groups:       atoms.Intern("groups"),
		Indices:      atoms.Intern("indices"),
		Enumerable:   atoms.Intern("enumerable"),
		Configurable: atoms.Intern("configurable"),
		Writable:     atoms.Intern("writable"),
		Get:          atoms.Intern("get"),
		Set:          atoms.Intern("set"),
	}

	// One-character strings for the ASCII range, shared by every character
	// read, take consecutive ids: the free list waits until they are pushed.
	charStrs := make([]StrID, 128)
	free := atoms.free
	atoms.free = nil
	for c := range charStrs {
		charStrs[c] = atoms.Alloc(string(rune(c)))
	}
	atoms.free = free

	// Assemble the VM with empty tables, then create the intrinsics.
	v := assemble(host, limits, atoms)
	v.Names = names
	v.CharStrs = charStrs
	v.CharVals = make([]Value, len(charStrs))
	for c, id := range charStrs {
		v.CharVals[c] = StrValue(id)
	}
	v.GlobalMap = make(map[Atom]Value)
	v.GlobalObj = NoID
	v.setupRealm()
	return v
}

// assemble returns a VM for host and limits over atoms with an empty heap
// and no realm: the run state, random seed, meters and fuel budget every new
// VM starts with, shared by New and Clone.
func assemble(host RunHost, limits Limits, atoms Strings) *Vm {
	// Seed the random source and allocate the run stacks.
	seed := uint64(time.Now().UnixNano())
	if seed == 0 {
		seed = 0x9e3779b97f4a7c15
	}
	v := &Vm{
		Atoms:   atoms,
		Stack:   make([]Slot, 0, 128),
		Frames:  make([]*Frame, 0, 64),
		Host:    host,
		Limits:  limits,
		Start:   time.Now(),
		Rng:     seed | 1,
		bigints: make(map[string]Id),

		forInSpare: NoID,
		// No getter runs for a read yet.
		getterRead: NoID,
	}

	// Resolve the caps, then configure optional meters and the fuel budget.
	v.applyCaps()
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
	return v
}

// setupRealm creates the intrinsic prototype objects every run relies on.
func (v *Vm) setupRealm() {
	// Object.prototype roots the chain; the other prototypes inherit from it.
	r := &v.Realm
	r.ObjectProto = v.Alloc(NewObj(NoID, ObjOrdinary))
	plain := func() Id { return v.Alloc(NewObj(r.ObjectProto, ObjOrdinary)) }

	// Function.prototype is itself a function, named "" with length 0,
	// that returns undefined.
	fp := NewObj(r.ObjectProto, ObjNative)
	fp.SetNative(&NativeData{Fn: func(*Vm, Value, []Value, Id) Res { return Ok(UndefValue()) }})
	r.FunctionProto = v.Alloc(fp)

	// Array.prototype is an array; the other prototypes are ordinary.
	r.ArrayProto = v.Alloc(NewObj(r.ObjectProto, ObjArray))
	r.StringProto = plain()
	r.NumberProto = plain()
	r.BooleanProto = plain()
	r.SymbolProto = plain()

	// The iterator, promise, collection, and RegExp prototypes are ordinary too.
	r.IterProto = plain()
	r.PromiseProto = plain()
	r.MapProto = plain()
	r.SetProto = plain()
	r.RegExpProto = plain()

	// Generator prototypes inherit from the iterator prototypes, and the function prototypes from Function.prototype.
	r.GeneratorProto = v.Alloc(NewObj(r.IterProto, ObjOrdinary))
	r.AsyncIterProto = plain()
	r.AsyncGeneratorProto = v.Alloc(NewObj(r.AsyncIterProto, ObjOrdinary))
	r.AsyncFromSyncProto = v.Alloc(NewObj(r.AsyncIterProto, ObjOrdinary))
	r.GeneratorFunctionProto = v.Alloc(NewObj(r.FunctionProto, ObjOrdinary))
	r.AsyncFunctionProto = v.Alloc(NewObj(r.FunctionProto, ObjOrdinary))
	r.AsyncGeneratorFunctionProto = v.Alloc(NewObj(r.FunctionProto, ObjOrdinary))

	// Function slots stay empty until the built-ins that own them are installed.
	r.PromiseThen = NoID
	r.FunctionCall = NoID
	r.FunctionApply = NoID
	r.ArgumentsValues = NoID

	// So do the functions the VM's shortcuts compare a callee or slot to.
	r.ArrayValues = NoID
	r.ArrayToString = NoID
	r.ArrayJoin = NoID
	r.IterNext = NoID
	r.ObjectEntries = NoID

	// Error prototypes carry their name and an empty message.
	errProto := func(parent Id, name string) Id {
		// Allocate the prototype and give it hidden name and message
		// properties, with room for the constructor Ctor links and Error's
		// toString.
		id := v.Alloc(NewObj(parent, ObjOrdinary))
		props := &v.Heap.Get(id).Props
		props.List = v.Heap.literalProps(4)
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
		r.BytesProtos[i], r.BytesCtors[i] = plain(), NoID
	}
	r.DecoderProto = plain()
	r.BigIntProto = NoID
	r.BufferProto = NoID
	r.URLProto, r.SearchParamsProto, r.HeadersProto = NoID, NoID, NoID
	r.IterHelperProto = NoID
	r.IterHelperNext = NoID

	// The objects Object.prototype.toString tags by identity are installed
	// later, each by its own builtin.
	r.MathObj = NoID
	r.JSONObj = NoID
	r.CryptoObj = NoID
	r.EncoderProto = NoID

	// Install the async iteration prototypes and the shared arguments values function.
	v.setupAsyncIteration()
	r.ArgumentsValues = v.nativeRes("argumentsValues", 0, argumentsValues).Obj()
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
	// Install the constants, templates, and function prototypes, with no template
	// objects made yet.
	v.LoadBigints(program)
	v.templates = program.Templates
	v.templateObjs = nil
	v.padTemplateObjs()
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
}

// bigKey returns the key bigints holds n under, its sign and then its words,
// in a buffer the next call reuses.
func (v *Vm) bigKey(n *big.Int) []byte {
	key := append(v.bigKeyBuf[:0], byte(n.Sign()))
	for _, w := range n.Bits() {
		key = binary.LittleEndian.AppendUint64(key, uint64(w))
	}
	if cap(key) <= maxBigKeyBuf {
		v.bigKeyBuf = key
	}
	return key
}

// maxBigKeyBuf is the largest key buffer a VM keeps.
const maxBigKeyBuf = 4096

// bigVal returns the interned BigInt value for n: each distinct value has
// one object. The object may keep n itself, so nothing may change n later.
func (v *Vm) bigVal(n *big.Int) Value {
	// A nil BigInt is zero. A value in the inline range is stored in the
	// Value itself, as BigVal and builtins/bigint store it, so a small
	// value has one representation whichever path made it.
	if n == nil {
		return bigInlineValue(0)
	}
	if n.IsInt64() {
		return v.bigInt64(n.Int64())
	}

	// A value already interned returns its existing object. A new one past
	// 128 bits charges its words, as psychoscript charges its large form.
	key := v.bigKey(n)
	if id, ok := v.bigints[string(key)]; ok {
		return BigValue(id)
	}
	if n.BitLen() > 127 {
		v.chargeHeap(8 * uint64(len(n.Bits())))
	}
	obj := NewObj(NoID, ObjBigInt)
	obj.SetBigInt(n)
	id := v.Alloc(obj)
	v.bigints[string(key)] = id
	return BigValue(id)
}

// bigInt64 returns the BigInt Value of x, which every int64 is inline:
// it needs no heap object, intern lookup or collection.
func (v *Vm) bigInt64(x int64) Value {
	return BigInt64Value(x)
}

// bigInlineMin and bigInlineMax bound the BigInts a Value stores in its Obj
// field alone; a wider int64 also stores its bits in Num.
const (
	bigInlineMin = -(1 << 30)
	bigInlineMax = 1<<30 - 1
)

// bigInlineValue returns the inline BigInt Value of x, which must lie in
// [bigInlineMin, bigInlineMax].
func bigInlineValue(x int64) Value {
	return BigValue(BigInline | Id(uint32(x))&^BigInline)
}

// BigInt64Value returns n as an inline BigInt Value. A value in the signed
// 31 bit range keeps its bits in the Obj field alone, with Num zero; a wider
// one keeps its low bits there too and all 64 in Num, which is then nonzero.
// Each int64 has exactly one encoding, so two inline BigInts are equal
// exactly when both fields match.
func BigInt64Value(n int64) Value {
	val := bigInlineValue(n)
	if n < bigInlineMin || n > bigInlineMax {
		val.Num = math.Float64frombits(uint64(n))
	}
	return val
}

// sameBigRep reports whether two BigInt Values have the same encoding: the
// same heap object, or the same inline value. Num carries raw int64 bits,
// which may read as NaN, so it compares bits rather than floats.
func sameBigRep(a, b Value) bool {
	return a.ref == b.ref && math.Float64bits(a.Num) == math.Float64bits(b.Num)
}

// ---------- allocation ----------

// Alloc stores obj on the heap and returns its Id; at the live object cap the run
// stops with DiagnosticObjectLimitExceeded. A program or module body's
// function object charges nothing, as the measure counts it nothing.
func (v *Vm) Alloc(obj Obj) Id {
	// Take a slot, charged unless it is a body's function object.
	var id Id
	var slot *Obj
	if c := obj.Closure(); c != nil && c.Proto.IsEntry {
		if v.Heap.Live() >= v.caps.objects {
			v.objectLimit()
		}
		id, slot = v.Heap.New(obj.Proto, obj.Kind)
	} else {
		id, slot = v.newObject(obj.Proto, obj.Kind)
	}
	*slot = obj
	return id
}

// newCell returns the index of an uninitialized cell, reusing one the last
// sweep freed, which it left uninitialized, before growing the table.
func (v *Vm) newCell() uint32 {
	if n := len(v.freeCells); n > 0 {
		idx := v.freeCells[n-1]
		v.freeCells = v.freeCells[:n-1]
		return idx
	}
	v.Cells = append(v.Cells, UninitValue())
	return uint32(len(v.Cells) - 1)
}

// wantSuspend asks the run to stop at its next safe point.
func (v *Vm) wantSuspend() {
	v.SuspendWanted = true
}

// stringsFull stops the run with DiagnosticStringLimitExceeded when the
// string table is at the live string cap (Limits.MaxStrings).
func (v *Vm) stringsFull() {
	if v.Atoms.AtLimit(v.caps.strings) {
		v.stringLimit()
	}
}

// objectLimit records the live object limit's fatal error, keeping any
// earlier one; the run ends at its next fuel check. Slots the collector
// freed and nothing reused yet do not count.
func (v *Vm) objectLimit() {
	if v.Fatal == nil {
		v.Fatal = &FatalError{
			Kind:    DiagnosticObjectLimitExceeded,
			Message: "Execution reached its live object limit of " + strconv.Itoa(v.caps.objects) + " (" + strconv.Itoa(v.Heap.Live()) + " live objects).",
		}
		v.stopSoon()
	}
}

// stringLimit records the live string limit's fatal error, keeping any
// earlier one; the run ends at its next fuel check.
func (v *Vm) stringLimit() {
	if v.Fatal == nil {
		v.Fatal = &FatalError{
			Kind:    DiagnosticStringLimitExceeded,
			Message: "Execution reached its live string limit of " + strconv.Itoa(v.caps.strings) + " (" + strconv.Itoa(v.Atoms.Live()) + " live strings).",
		}
		v.stopSoon()
	}
}

// OutOfMemory records a fatal memory failure; the run ends at its next fuel check.
func (v *Vm) OutOfMemory() {
	if v.Fatal == nil {
		v.Fatal = &FatalError{Kind: DiagnosticMemoryLimitExceeded, Message: "Execution exceeded its memory limit."}
		v.stopSoon()
	}
}

// stopSoon makes the next step check the clock, where a fatal error ends the run.
func (v *Vm) stopSoon() {
	v.settleBudget()
	v.Host.Meter.Fuel = 1
	v.rebudget()
}

// chargeHeap adds n bytes to the heap meter's allocation debt, if
// metering. Where a collection can run, debt past the limit lowers the
// step budget, so the next back-edge or native call requests the
// collection rather than the end of the budget, before which a stretch
// of large allocations could overshoot the limit many times over. Where
// none can, the debt waits for the budget's end, where heapPoint
// measures what is reachable, as psychoscript's charge_heap leaves it
// to its next heap_point (heap.rs 256): checked sooner, a native's
// result that is garbage by the next step would count against the limit
// when psychoscript's measure never sees it.
//
// The debt below the limit, nearly every charge, takes the inlined test;
// the rest is chargeOver, out of line, so every allocation site inlines
// chargeHeap. A meter without a limit (zero) calls chargeOver on every
// charge, where the zero ceiling ends it; before the split every charge
// paid that call.
func (v *Vm) chargeHeap(n uint64) {
	if m := v.HeapMeter; m != nil {
		m.Debt += n
		if m.Debt > m.Limit {
			v.chargeOver()
		}
	}
}

// chargeOver is chargeHeap's step for a debt past the meter's limit: where a
// collection can run, it lowers the step budget. A zero limit is none, and
// its ceiling, zero too, is never past it.
//
//go:noinline
func (v *Vm) chargeOver() {
	if m := v.HeapMeter; v.heapCeiling(m) > m.Limit {
		v.budgetSoon()
	}
}

// concatPair is Strings.ConcatPair counted by the heap meter, within
// MaxStringLen text bytes: a longer join makes nothing and reports false,
// for the caller to throw stringLengthError as psychoscript's concat_ids
// (ops.rs 2723) does.
//
// It charges what psychoscript's charge_concat (vm.rs 1545) charges for
// a + b: a new string and every byte it copies, or only b's bytes when it
// appends to a's buffer in place. IsoJS appends in place to its
// extensible string and links a rope instead of copying, so a rope or
// extensible a counts as appended to, as a string grown by += is in
// psychoscript. An empty operand makes no string and charges nothing, nor
// does a join past MaxStringLen, which throws before it copies. The join
// reports the copied bytes from the lengths it measures, so the charge
// reads neither operand again.
func (v *Vm) concatPair(a, b StrID) (StrID, bool) {
	id, copied, ok := v.Atoms.concatPairCopied(a, b, MaxStringLen)
	if copied != 0 {
		v.chargeHeap(stringBytes + 2*uint64(copied))
	}
	return id, ok
}

// stringLengthError is the RangeError a join past MaxStringLen text bytes
// throws, as psychoscript's + and template joins do (ops.rs 2709-2731,
// vm.rs 6990 and 7019).
func (v *Vm) stringLengthError() *Value {
	errVal := v.RangeError("Invalid string length")
	return &errVal
}

// ChargeElements charges the heap meter for n elements a built-in adds
// to an array, as psychoscript's charge_elements does.
func (v *Vm) ChargeElements(n int) {
	if v.HeapMeter != nil {
		v.chargeHeap(uint64(n) * elementBytes)
	}
}

// admitHeap admits n bytes about to be allocated, as psychoscript's
// heap_admit does before a large backing (heap.rs 305): what would take
// the debt past the limit is measured first, and refused when the live heap plus n still passes the limit. A refusal
// records the memory limit's fatal error and returns false, and the
// caller allocates nothing. It charges nothing; the allocation charges as
// usual. A run that already failed admits nothing. The ceiling above the
// limit bounds only allocations no admission precedes, so admission is
// against the limit itself; the measure costs one mark of the live heap
// per refused or near-limit admission.
func (v *Vm) admitHeap(n uint64) bool {
	// Without a limit everything is admitted; within the limit, as long
	// as the run has not failed, so are n bytes.
	m := v.HeapMeter
	if m == nil || m.Limit == 0 {
		return true
	}
	if v.Fatal == nil && satAdd(m.Debt, n) <= m.Limit {
		return true
	}

	// The debt counts garbage the last measure did not see: measure what
	// is reachable, then admit what fits beside it.
	if v.Fatal == nil && v.gc.err == nil {
		v.measureInPlace()
		if v.Fatal == nil && satAdd(m.Debt, n) <= m.Limit {
			return true
		}
	}
	v.OutOfMemory()
	return false
}

// AdmitHeap is admitHeap for a built-in about to allocate n bytes of
// storage, or n array elements when items is set: it returns the fatal
// error's throw, which no handler catches, when the limit refuses them.
func (v *Vm) AdmitHeap(n int, items bool) error {
	bytes := uint64(n)
	if items {
		bytes *= elementBytes
	}
	if v.admitHeap(bytes) {
		return nil
	}
	return v.Throw(UndefValue())
}

// NewObject allocates an ordinary object inheriting from Object.prototype.
func (v *Vm) NewObject() Id {
	id, _ := v.newObject(v.Realm.ObjectProto, ObjOrdinary)
	return id
}

// newObject allocates an object of kind inheriting from proto, filled in
// place, and returns its Id and a pointer to it. It charges the heap meter
// objectBytes, so a run that keeps small objects reaches its heap limit
// where psychoscript's does, before the live object limit.
func (v *Vm) newObject(proto Id, kind ObjKind) (Id, *Obj) {
	if v.Heap.Live() >= v.caps.objects {
		v.objectLimit()
	}
	v.chargeHeap(objectBytes)
	return v.Heap.New(proto, kind)
}

// NewArrayCopy allocates an array holding a copy of items, its storage
// carved from a shared block when it is small, and returns its Id. The Id
// comes back in a register; a returned Value goes through memory, and the
// caller's 16 byte reload of it cannot forward from the narrow stores that
// built it.
func (v *Vm) NewArrayCopy(items []Value) Id {
	return v.newArray(append(v.Heap.literalItems(len(items)), items...))
}

// NewMatchArray allocates a RegExp match result array with items and own data
// properties index, input, and groups filled in one slab carve using a cached
// shared shape. extraProps reserves room for an additional indices property.
func (v *Vm) NewMatchArray(items []Value, index, input, groups Value, extraProps int) Id {
	// Allocate the match array and reuse or carve its property storage once.
	id := v.NewArrayCopy(items)
	obj := v.Heap.Get(id)
	need := 3 + extraProps
	if cap(obj.Props.List) < need {
		obj.Props.List = v.Heap.literalProps(need)
	}
	if groups.Kind == KindObj {
		v.markContained(groups)
	}

	// Fill index, input, and groups in place.
	obj.Props.List = obj.Props.List[:3]
	props := obj.Props.List
	props[0] = Prop{Value: index, Key: v.Names.Index, Flags: PropDefault}
	props[1] = Prop{Value: input, Key: v.Names.Input, Flags: PropDefault}
	props[2] = Prop{Value: groups, Key: v.Names.Groups, Flags: PropDefault}

	// Attach the shared match array shape, creating it once per heap.
	shape := v.Heap.matchShape
	if shape == 0 {
		shape = v.Heap.addShape(0, 0, v.Names.Index)
		shape = v.Heap.addShape(shape, 1, v.Names.Input)
		shape = v.Heap.addShape(shape, 2, v.Names.Groups)
		v.Heap.matchShape = shape
	}
	obj.Props.Shape = shape
	return id
}

// NewItems returns n elements of storage for a new array, carved from a
// shared block when n is small as NewArrayCopy carves its copy. The caller
// fills every element and passes the list to NewArray once, so a builtin
// that knows its result's length builds the array without a list of its
// own or a copy from a stack buffer.
func (v *Vm) NewItems(n int) []Value {
	return v.Heap.literalItems(n)[:n]
}

// NewPair allocates the two element array [a, b], an entry pair, its
// storage carved from the shared block and filled in place without the
// copy NewArrayCopy makes; it returns the Id as NewArrayCopy does.
func (v *Vm) NewPair(a, b Value) Id {
	items := v.Heap.itemSlab.carve(2)[:2]
	items[0], items[1] = a, b
	return v.newArray(items)
}

// NewArray allocates an array holding items.
func (v *Vm) NewArray(items []Value) Value {
	return ObjValue(v.newArray(items))
}

// newArray allocates an array holding items and returns its Id.
func (v *Vm) newArray(items []Value) Id {
	// Charge the elements, record them as stored, then allocate.
	v.chargeHeap(elementBytes * uint64(len(items)))
	v.markContainedAll(items)
	id, obj := v.newObject(v.Realm.ArrayProto, ObjArray)
	obj.Items = items
	return id
}

// NsRef makes a new namespace reference value for path. It has no
// prototype: every string key it is read at is a path under it.
func (v *Vm) NsRef(path NsPath) Value {
	obj := NewObj(NoID, ObjNamespace)
	p := path
	obj.SetNs(&p)
	return ObjValue(v.Alloc(obj))
}

// ---------- strings ----------

// CharStr returns the one-code-unit string for c, shared for ASCII. Other
// text outside the surrogates is encoded on the stack and copied into the
// string table's text block; a lone surrogate takes its mark.
func (v *Vm) CharStr(c uint16) Value {
	if int(c) < len(v.CharVals) {
		return v.CharVals[c]
	}
	if c < 0xD800 || c > 0xDFFF {
		var b [3]byte
		return v.BytesVal(utf8.AppendRune(b[:0], rune(c)))
	}
	return v.StringVal(StringFromUnits([]uint16{c}))
}

// concatTexts returns the concatenation of texts, the text of stored
// strings, as one new string within the live string limit, charging the
// heap meter for the bytes it copies. A join past MaxStringLen text bytes
// throws stringLengthError before it makes anything, as psychoscript's
// Op::Concat does (vm.rs 6989-7001).
func (v *Vm) concatTexts(texts []string) (Value, *Value) {
	// Check the length and the limit and charge the copy, then join.
	total := 0
	for _, t := range texts {
		total += len(t)
	}
	if total > MaxStringLen {
		return Value{}, v.stringLengthError()
	}
	if v.Atoms.Len() >= v.caps.strings {
		v.stringsFull()
	}
	if v.HeapMeter != nil {
		v.chargeHeap(stringBytes + 2*uint64(total))
	}
	return StrValue(v.Atoms.ConcatTexts(texts)), nil
}

// concatParts joins the texts of parts into one new string. Up to eight
// parts, a number's text is laid out in a buffer on the Go stack that the
// join copies from, so a template's number parts allocate nothing of their
// own; the texts are stored by index so that buffer never escapes.
func (v *Vm) concatParts(parts []Value) (Value, *Value) {
	// More parts than the inline array holds take the plain path.
	var inline [8]string
	if len(parts) > len(inline) {
		texts := make([]string, len(parts))
		for i, part := range parts {
			s, errVal := v.toStringText(part)
			if errVal != nil {
				return Value{}, errVal
			}
			texts[i] = s
		}
		return v.concatTexts(texts)
	}

	// Gather each part's text while tracking whether every part is pure ASCII.
	var digits [96]byte
	num := digits[:0]
	allASCII := true
	total := 0
	for i := range parts {
		part := &parts[i]
		switch part.Kind {
		case KindNum:
			at := len(num)
			num = appendJSNumber(num, part.Num)
			s := unsafe.String(&num[at], len(num)-at)
			inline[i] = s
			total += len(s)
		case KindStr:
			s, ascii := v.Atoms.textAndASCII(part.Str())
			if !ascii {
				allASCII = false
			}
			inline[i] = s
			total += len(s)
		default:
			s, errVal := v.toStringText(*part)
			if errVal != nil {
				return Value{}, errVal
			}
			if allASCII && !IsASCIIString(s) {
				allASCII = false
			}
			inline[i] = s
			total += len(s)
		}
	}

	// Join ASCII parts directly without scanning for surrogate marks or measuring UTF-16 units.
	if allASCII {
		if total > MaxStringLen {
			return Value{}, v.stringLengthError()
		}
		if v.Atoms.Len() >= v.caps.strings {
			v.stringsFull()
		}
		if v.HeapMeter != nil {
			v.chargeHeap(stringBytes + 2*uint64(total))
		}
		return StrValue(v.Atoms.ConcatTextsASCII(inline[:len(parts)], total)), nil
	}
	return v.concatTexts(inline[:len(parts)])
}

// StrVal allocates a string value with text s.
func (v *Vm) StrVal(s string) Value {
	return v.StringVal(s)
}

// CodeStrVal allocates the string value of a literal in a program's
// source, which charges the heap meter nothing and the measure counts
// nothing for, as psychoscript's compiled constants.
func (v *Vm) CodeStrVal(s string) Value {
	// A literal of one character is the shared string; other text takes a
	// slot within the live string limit, marked as source text.
	s = pairMarks(s)
	if len(s) == 1 && int(s[0]) < len(v.CharVals) {
		return v.CharVals[s[0]]
	}
	if a, ok := v.Atoms.lookupInterned(s); ok {
		if id := v.Atoms.AtomStrs[a]; id >= v.gc.baseStrs {
			v.Atoms.bufs.At(int(id)).setCode()
			return StrValue(id)
		}
	}
	if v.Atoms.Len() >= v.caps.strings {
		v.stringsFull()
	}
	id := v.Atoms.allocPaired(s)
	v.Atoms.bufs.At(int(id)).setCode()
	return StrValue(id)
}

// StringVal allocates a string value with text s, charging the heap meter.
func (v *Vm) StringVal(s string) Value {
	return StrValue(v.pairedStr(pairMarks(s)))
}

// pairedStr allocates text that needs no pairMarks pass (see
// Strings.allocPaired) and returns its id. The id travels in a register: a
// returned Value is built in memory with narrow stores, and the caller's 16
// byte load of it stalls on them.
func (v *Vm) pairedStr(s string) StrID {
	// One ASCII character is the shared string CharStr returns, so loops
	// that read characters take no table slots.
	if len(s) == 1 && int(s[0]) < len(v.CharVals) {
		return v.CharVals[s[0]].Str()
	}

	// Other text takes a new slot, within the live string limit.
	if v.Atoms.Len() >= v.caps.strings {
		v.stringsFull()
	}
	v.chargeHeap(stringBytes + 2*uint64(len(s)))
	return v.Atoms.allocPaired(s)
}

// ASCIIStringVal is StringVal for text s that the caller knows is all
// ASCII, such as a slice of ASCII text: it skips the mark pass and records
// the unit count, so a later length or unit read does not measure s.
func (v *Vm) ASCIIStringVal(s string) Value { return StrValue(v.ASCIIStr(s)) }

// ASCIIStr is ASCIIStringVal returning the string's id in a register. A
// caller filling a Value slot builds the Value there itself: a Value
// returned through memory is written in narrow stores, and a whole Value
// load right after them cannot be forwarded and stalls.
func (v *Vm) ASCIIStr(s string) StrID {
	// One character is the shared string; other text takes a new slot.
	if len(s) == 1 && int(s[0]) < len(v.CharVals) {
		return v.CharVals[s[0]].Str()
	}
	if v.Atoms.Len() >= v.caps.strings {
		v.stringsFull()
	}
	v.chargeHeap(stringBytes + 2*uint64(len(s)))
	return v.Atoms.allocASCII(s)
}

// SliceVal returns units [start, end) of non-ASCII string id as a string
// value that shares id's text, or ok false when the caller should copy the
// range. It keeps the units of the result at hand, since what a program
// slices off a long text it reads next.
func (v *Vm) SliceVal(id StrID, start, end int) (val Value, ok bool) {
	// Take the shared range, if sharing is worth it.
	text, units, ok := v.Atoms.sliceShared(id, start, end)
	if !ok {
		return Value{}, false
	}

	// Store it with its measured form, and cache its units.
	ascii := len(text) == len(units)
	out := v.pairedStr(text)
	e := v.Atoms.bufs.At(int(out))
	e.setUnits(uint32(len(units))+1, ascii)
	if !ascii {
		v.Atoms.lastUnits = unitsCache{units: units, id: out}
	}
	return StrValue(out), true
}

// ASCIIBytesVal is ASCIIStringVal for text b that the caller built in its
// own buffer, such as a formatted number: the text is copied into the
// string table's shared text block, so it costs no allocation of its own,
// and b is not kept.
func (v *Vm) ASCIIBytesVal(b []byte) Value {
	// One character is the shared string; other text takes a new slot.
	if len(b) == 1 && int(b[0]) < len(v.CharVals) {
		return v.CharVals[b[0]]
	}
	if v.Atoms.Len() >= v.caps.strings {
		v.stringsFull()
	}
	v.chargeHeap(stringBytes + 2*uint64(len(b)))

	// Copy the text into the block and store it as a leaf.
	out := v.Atoms.shortText(len(b))
	copy(out, b)
	return StrValue(v.Atoms.allocASCII(unsafe.String(unsafe.SliceData(out), len(out))))
}

// BytesVal allocates a string value with a copy of VM text b, which the
// caller may reuse after. Text of up to shortTextMax bytes without a lone
// surrogate mark is copied into the string table's text block, ASCII text
// recorded as measured as ASCIIBytesVal records it, so a builtin that
// builds a short result in a stack buffer allocates nothing of its own.
// Longer text, or text whose marks need pairing, takes a copy of its own.
func (v *Vm) BytesVal(b []byte) Value {
	// Empty, long or marked text goes through StringVal on a copy. ASCII
	// text is tested first: a mark is never ASCII, so it needs no mark scan.
	s := unsafe.String(unsafe.SliceData(b), len(b))
	switch {
	case len(b) == 0 || len(b) > shortTextMax:
		return v.StringVal(string(b))
	case asciiPrefix(s) == len(s):
		return v.ASCIIBytesVal(b)
	case HasMark(s):
		return v.StringVal(string(b))
	}

	// Other short text is copied into the block as a leaf.
	out := v.Atoms.shortText(len(b))
	copy(out, b)
	return StrValue(v.pairedStr(unsafe.String(unsafe.SliceData(out), len(out))))
}

// OwnedBytesVal allocates a string value whose text is b itself, without a
// copy: the caller gives up b and never writes it again. A builtin that
// built a long result in a heap buffer of its own makes its string with no
// second allocation, as strings.Builder.String does.
func (v *Vm) OwnedBytesVal(b []byte) Value {
	return v.StringVal(unsafe.String(unsafe.SliceData(b), len(b)))
}

// OwnedASCIIBytesVal allocates an ASCII string value whose text is b itself,
// without copying, scanning for surrogate marks, or measuring UTF-16 units.
// The caller gives up ownership of b.
func (v *Vm) OwnedASCIIBytesVal(b []byte) Value {
	if len(b) == 1 && int(b[0]) < len(v.CharVals) {
		return v.CharVals[b[0]]
	}
	if v.Atoms.Len() >= v.caps.strings {
		v.stringsFull()
	}
	v.chargeHeap(stringBytes + 2*uint64(len(b)))
	return StrValue(v.Atoms.allocASCII(unsafe.String(unsafe.SliceData(b), len(b))))
}

// TextAndASCII returns string id's text and whether it is known pure ASCII.
func (v *Vm) TextAndASCII(id StrID) (string, bool) {
	return v.Atoms.textAndASCII(id)
}

// NumberStringVal returns x's Number::toString(10) text as a string value,
// formatted in a stack buffer and copied into the string table's text block.
func (v *Vm) NumberStringVal(x float64) Value {
	var buf [32]byte
	return v.ASCIIBytesVal(appendJSNumber(buf[:0], x))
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

// StrAt returns the index of the first string in items at or after from
// whose text is string id's, or -1, as StrictEq and SameValueZero find a
// string: holes and other kinds never match. The target's text is read
// once and each flat entry is compared in place, so a scan pays no
// equality dispatch or second table read per element.
func (v *Vm) StrAt(items []Value, from int, id StrID) int {
	// Compare by id first, then by text.
	text := v.Atoms.Get(id)
	for i := from; i < len(items); i++ {
		if x := items[i]; x.Kind == KindStr && (x.Str() == id || v.Atoms.TextIs(x.Str(), text)) {
			return i
		}
	}
	return -1
}

// StrictEq implements ECMAScript strict equality (===).
func (v *Vm) StrictEq(a, b Value) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case KindNum:
		return a.Num == b.Num
	case KindStr:
		// Two shared one character strings are equal only as one id.
		x, y := a.Str(), b.Str()
		if x == y {
			return true
		}
		if c0 := v.CharStrs[0]; uint32(x-c0) < 128 && uint32(y-c0) < 128 {
			return false
		}
		return v.Atoms.Get(x) == v.Atoms.Get(y)
	case KindObj:
		return a.Obj() == b.Obj()
	case KindBig:
		// Equal inline BigInts share one encoding and interned ones one
		// object. Wide inline values can share an id, so Num counts too.
		if sameBigRep(a, b) {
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
		return a.Sym() == b.Sym()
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
	// Allocate the error object with room for its hidden message and stack,
	// then add both.
	obj := NewObj(proto, ObjError)
	obj.Props.List = v.Heap.literalProps(2)
	id := v.Alloc(obj)
	text := v.StrVal(msg)
	v.Heap.Get(id).Props.PushNew(v.Names.Message, text, PropHidden)
	v.addStack(id, v.StrVal(""))
	return ObjValue(id)
}

// NewErrorObject creates the error an Error constructor returns: an error
// object over proto with a hidden message only when one was given, a stack,
// and the failure record uncaught errors report.
func (v *Vm) NewErrorObject(proto Id, msg string, hasMsg bool) Id {
	// Allocate the error with room for its message and stack, and give it a
	// message only when one was passed.
	obj := NewObj(proto, ObjError)
	obj.Props.List = v.Heap.literalProps(2)
	id := v.Alloc(obj)
	if hasMsg {
		v.Heap.Get(id).Props.PushNew(v.Names.Message, v.StrVal(msg), PropHidden)
	}
	v.addStack(id, v.stackVal(0, false))
	v.Heap.Get(id).SetFailure(v.Heap.newFailure(DiagnosticExecutionFailure, msg))
	return id
}

// Failure creates an interpreter failure: a program error that also records its diagnostic kind.
func (v *Vm) Failure(proto Id, msg string, kind DiagnosticKind) Value {
	e := v.MakeError(proto, msg)
	if e.Kind == KindObj {
		v.Heap.Get(e.Obj()).SetFailure(v.Heap.newFailure(kind, msg))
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

// tickDue charges one step, a back-edge, a function call or a job, and
// reports whether the caller must settle it with tick: the budget ran out or
// an interrupt is pending. It is small enough to inline, so the common case
// costs a decrement and two tests.
func (v *Vm) tickDue() bool {
	v.budget--
	return v.budget <= 0 || v.interrupted.Load()
}

// tick settles a step that tickDue flagged. It returns the value to throw, or
// nil to continue. An interrupt refunds the step, so it costs no fuel.
func (v *Vm) tick() *Value {
	if v.interrupted.Load() {
		v.budget++
		errVal := v.Failure(v.Realm.ErrorProto, "Execution interrupted.", DiagnosticExecutionFailure)
		return &errVal
	}
	if v.budget <= 0 {
		if r := v.budgetOut(true); r.IsErr {
			errVal := r.Err
			return &errVal
		}
	}
	return nil
}

// spend charges n units of fuel where the clock is not checked. When a
// collection is wanted, the refilled budget is lowered again to one step:
// spend is not a safe point, and a loop whose iterations each call a native
// would otherwise refill the budget here every time and never let its
// back-edge reach the safe point.
//
// The charge stays small enough to inline at every native call; settling an
// empty budget is the rare branch and lives in spendOut.
func (v *Vm) spend(n int32) {
	v.budget -= n
	v.Host.Meter.Fuel += n
	if v.budget <= 0 {
		v.spendOut()
	}
}

// spendOut settles the budget spend emptied and, when a collection is wanted,
// lowers the refilled budget again.
func (v *Vm) spendOut() {
	v.budgetOut(false)
	if v.gc.wanted {
		v.requestCollect()
	}
}

// budgetOut settles a spent budget: enforces the step cap, hands over to the host,
// checks the heap and, when check is set and fuel ran out, the clock.
func (v *Vm) budgetOut(check bool) Res {
	// An interrupt from another goroutine fails the run immediately.
	if v.interrupted.Load() {
		return ErrRes(v.Failure(v.Realm.ErrorProto, "Execution interrupted.", DiagnosticExecutionFailure))
	}

	// Charge the spent steps to the meters, then fail when the step cap is passed.
	spent := v.budgetStart - v.budget
	v.settleBudget()
	if cap := v.Limits.MaxSteps; cap != nil && v.Host.Meter.Steps > *cap {
		v.stepExceeded(*cap)
		return ErrRes(UndefValue())
	}

	// Hand over to the host when its countdown runs out, and check the heap meter.
	if v.Host.Meter.Handover <= 0 {
		v.Host.Meter.Handover = HandoverFuel
		v.handover()
	}
	if v.HeapMeter != nil {
		v.heapPoint(uint64(max(spent, 0)))
	}
	if v.Limits.Collect {
		v.collectDue()
	}

	// When fuel ran out, restart it, run the checkpoint, and check the clock, then
	// reset the budget.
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
	// Subtract the spent steps from the handover and fuel counters, add them to
	// the step count when a step cap is set, and restart the budget count.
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
	// Take the nearer check, then cap it by the steps left and, while a
	// collection is wanted, by gcRecheck so a safe point comes soon.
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
	if v.gc.wanted {
		b = min(b, gcRecheck)
	}
	v.budget = b
	v.budgetStart = b
}

// stepExceeded records the step-cap fatal error, keeping any earlier one.
func (v *Vm) stepExceeded(cap uint64) {
	if v.Fatal == nil {
		v.Fatal = &FatalError{
			Kind:    DiagnosticStepExceeded,
			Message: "The program ran more than " + strconv.FormatUint(cap, 10) + " steps.",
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

// heapPoint checks the heap meter's debt. Past the limit but below the
// ceiling a collection is requested to measure. Past the ceiling, which
// is the limit itself where no collection can run, the live heap is
// measured in place, as psychoscript's heap_point does (heap.rs 374), so
// the run ends only when what is reachable exceeds the limit; garbage
// alone never ends it. Like psychoscript's due, a measure waits until a
// sixteenth of the limit was allocated since the last, so a run that
// keeps its live bytes near the limit marks at most once per limit/16
// bytes it allocates.
//
// Where a collection can run, chargeHeap brings the check forward to
// the step after the charge, which psychoscript does not, and that step
// can hold a native's result the next one drops. The first check past
// the ceiling therefore requests a collection, and only the next check
// still past it measures in place, so the stretch with no safe point
// overshoots the ceiling by at most one step's allocations.
func (v *Vm) heapPoint(_ uint64) {
	// Within the limit nothing is due; below the ceiling a collection
	// decides.
	m := v.HeapMeter
	if m == nil || m.Limit == 0 || m.Debt <= m.Limit {
		return
	}
	ceiling := v.heapCeiling(m)
	if m.Debt <= ceiling || (ceiling > m.Limit && !v.gc.overCeiling) {
		v.gc.overCeiling = m.Debt > ceiling
		v.requestCollect()
		return
	}

	// Measure what is reachable once enough was allocated since the
	// last measure; a collector that already failed cannot, so the debt
	// decides.
	if v.gc.err == nil {
		if !m.measureDue() {
			return
		}
		v.measureInPlace()
		if v.gc.err == nil {
			return
		}
	}
	v.OutOfMemory()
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

// padTemplateObjs gives every tagged template site a cache entry, NoID until
// the site first runs, so a site appended after load still returns one
// strings array for every evaluation.
func (v *Vm) padTemplateObjs() {
	for len(v.templateObjs) < len(v.templates) {
		v.templateObjs = append(v.templateObjs, NoID)
	}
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

// StartRun starts a new run on a VM that outlives one: it restarts the timeout
// clock and the step count, so Limits.TimeoutMS and Limits.MaxSteps bound each
// run rather than the VM's whole life. It does not clear a fatal error already
// recorded, nor the heap meter's debt.
func (v *Vm) StartRun() {
	// A run starts a new job, with clocks and budgets of its own.
	v.nextJob()
	v.Start = time.Now()
	if !v.cpu.on {
		v.cpu.used = 0
	}
	v.cpu.waited = 0
	v.startStepBudget()
	v.sliceRestart()
}

// StartRoundtrip starts counting steps for the round-trip test mode, suspending every every steps.
func (v *Vm) StartRoundtrip(every uint32) {
	v.RoundtripEvery = every
	v.settleBudget()
	v.Host.Meter.Fuel = int32(every)
	v.rebudget()
}

// BudgetPoint is a safe point in a long built-in loop, psychoscript's
// budget_point (builtins/mod.rs 360): every mask+1 iterations it checks
// the run's time and slice limits and its heap meter, so a built-in that
// stays in Go for a long time still respects them. Over a limit it
// returns the fatal error's throw, which no handler catches. A short
// loop pays one bit test an iteration.
func (v *Vm) BudgetPoint(iter, mask int) error {
	if iter&mask != mask {
		return nil
	}
	return v.budgetPointSlow()
}

// budgetPointSlow is BudgetPoint's check, out of line.
func (v *Vm) budgetPointSlow() error {
	// The heap goes first so an exhausted heap, not the clock, names the
	// failure; CheckTime then reports any fatal error.
	v.builtinHeapCheck()
	if r := v.CheckTime(); r.IsErr {
		return v.Throw(UndefValue())
	}
	return nil
}

// BudgetPointRooted is BudgetPoint for a loop that holds Values only in
// Go locals, psychoscript's budget_point_rooted (builtins/mod.rs 385):
// when a measure is due, push puts them on the stack for its length, so
// they count. push runs only then, so a loop that roots what it has built
// so far pays for it once per measure, not once per check.
func (v *Vm) BudgetPointRooted(iter, mask int, push func(*Vm)) error {
	if iter&mask != mask {
		return nil
	}
	v.heapPointRooted(push)
	if r := v.CheckTime(); r.IsErr {
		return v.Throw(UndefValue())
	}
	return nil
}

// HeapPointRooted measures the heap when due with the Values push puts on
// the stack among the roots, psychoscript's heap_point_rooted (heap.rs
// 385), as a built-in returns a result it built in Go. Over the limit it
// returns the fatal error's throw, which no handler catches.
func (v *Vm) HeapPointRooted(push func(*Vm)) error {
	if v.HeapMeter == nil {
		return nil
	}
	v.heapPointRooted(push)
	if v.Fatal != nil {
		return v.Throw(UndefValue())
	}
	return nil
}

// PushRoot puts val on the stack as a root for a measure. Only a push that
// BudgetPointRooted or HeapPointRooted runs may call it; they take what it
// pushed off again.
func (v *Vm) PushRoot(val Value) {
	v.Stack = append(v.Stack, val)
}

// heapPointRooted runs builtinHeapCheck with push's Values on the stack
// when a measure is due. Every measure builtinHeapCheck takes needs
// measureDue, so a check that is not due needs no roots.
func (v *Vm) heapPointRooted(push func(*Vm)) {
	// Check without roots when no measure is due.
	m := v.HeapMeter
	if m == nil || v.Fatal != nil || !m.measureDue() {
		v.builtinHeapCheck()
		return
	}

	// Root push's Values above the stack top for the measure.
	base := len(v.Stack)
	push(v)
	v.builtinHeapCheck()
	clear(v.Stack[base:])
	v.Stack = v.Stack[:base]
}

// builtinHeapCheck is the heap check at a built-in's safe point. While a
// collection can run, the live heap is measured here when due rather than
// at the next safe point, which a native's loop does not reach.
func (v *Vm) builtinHeapCheck() {
	if m := v.HeapMeter; m != nil && v.Fatal == nil && v.heapCeiling(m) > m.Limit && m.measureDue() {
		v.measureInPlace()
	}
	v.heapPoint(0)
}

// CheckTime fails the run if it has a fatal error, exceeded its timeout, or ran too long without awaiting.
func (v *Vm) CheckTime() Res {
	if v.Fatal != nil {
		return ErrRes(UndefValue())
	}
	if ms := v.Limits.TimeoutMS; ms != nil && (uint64(v.elapsed().Milliseconds()) >= *ms || v.waitOver(*ms)) {
		v.Fatal = &FatalError{
			Kind:    DiagnosticTimeoutExceeded,
			Message: "Execution timed out after " + strconv.FormatUint(*ms, 10) + "ms.",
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
			Message: "The program ran longer than " + strconv.FormatUint(ms, 10) + "ms without awaiting.",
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
	// An empty stack pops as undefined.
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

// reshape gives obj a fresh unique shape after its property layout changed, invalidating inline caches.
func (v *Vm) reshape(obj *Obj) {
	obj.Props.Shape = v.Heap.uniqueShape()
}

// arrayIndex parses s as a canonical array index.
func arrayIndex(s string) (int, bool) {
	// Reject empty, too long and leading-zero names before scanning.
	if s == "" || len(s) > 10 || (len(s) > 1 && s[0] == '0') {
		return 0, false
	}

	// Parse by hand: every property read on an array asks, and
	// strconv.ParseUint allocates an error for each non-numeric name.
	var n uint64
	for i := 0; i < len(s); i++ {
		d := s[i] - '0'
		if d > 9 {
			return 0, false
		}
		n = n*10 + uint64(d)
	}

	// 2^32-1 is the largest length, not an index.
	if n >= math.MaxUint32 {
		return 0, false
	}
	return int(n), true
}

// getProp reads key from object id along its prototype chain, calling a getter with receiver.
func (v *Vm) getProp(id Id, key Atom, receiver Value) Res {
	for cur := id; cur != NoID && int(cur) < v.Heap.Len(); {
		obj := v.Heap.Get(cur)
		if obj.Kind == ObjProxy {
			return v.proxyGet(obj.Proxy(), key, receiver)
		}
		if obj.Kind == ObjNamespace {
			return Ok(v.nsMember(cur, key))
		}
		if obj.Kind == ObjArray {
			// A sparse array's length and far elements are own properties.
			if key == v.Names.Length && obj.Flags&FlagSparse == 0 {
				return Ok(NumValue(float64(len(obj.Items))))
			}
			// A hole is no own property; the read goes on to the prototype.
			if idx, ok := v.Atoms.AtomIndex(key); ok && idx < len(obj.Items) && obj.Items[idx].Kind != KindUninit {
				return Ok(obj.Items[idx])
			}
		}
		// An arguments object's present item shadows any property, and so do
		// a String wrapper's length and units. The kinds are tested here
		// because the helpers are too large to inline.
		if obj.Kind == ObjArguments {
			if idx, ok := v.argItem(obj, key); ok && obj.Items[idx].Kind != KindUninit {
				return Ok(obj.Items[idx])
			}
		}
		if obj.Kind == ObjWrapper {
			if s, ok := v.wrapperSlot(obj, key); ok {
				return Ok(s.Value)
			}
		}
		// A typed array answers every index itself, in range or not. As
		// a prototype it answers none: psychoscript reads only the read's
		// own object's elements and goes on up the chain past them.
		if b := typedView(obj); b != nil && cur == id {
			if idx, ok := v.typedIndex(key); ok {
				return Ok(v.typedGet(cur, b, idx))
			}
		}
		if p, ok := obj.Props.Get(key); ok {
			if p.IsAccessor() {
				if g, ok := callableHalf(v.Heap.Getter(p)); ok {
					return v.readGetter(g.Obj(), key, receiver)
				}
				return Ok(UndefValue())
			}
			if p.Flags&PropPendingStack != 0 {
				return Ok(v.fixStack(cur, p))
			}
			return Ok(p.Value)
		}
		if obj.Kind == ObjClosure || obj.Kind == ObjNative {
			if cur == id && key == v.Names.Prototype {
				if pv, ok := v.ensureFuncPrototype(cur); ok {
					return Ok(pv)
				}
			}
			if val, ok := v.funcVirtual(obj, key); ok {
				return Ok(val)
			}
		}
		cur = obj.Proto
	}
	return Ok(UndefValue())
}

// ensureFuncPrototype lazily allocates fn.prototype = { constructor: fn } for
// regular non-arrow, non-async functions when Limits.AllowFunctionConstructors
// is enabled.
func (v *Vm) ensureFuncPrototype(id Id) (Value, bool) {
	if !v.Limits.AllowFunctionConstructors {
		return Value{}, false
	}
	obj := v.Heap.Get(id)
	if obj.Kind != ObjClosure {
		return Value{}, false
	}
	c := obj.Closure()
	if c == nil || c.Proto.IsArrow || c.Proto.IsAsync || c.Proto.IsGen || c.Proto.IsCtor {
		return Value{}, false
	}
	if p, ok := obj.Props.Get(v.Names.Prototype); ok {
		return p.Value, true
	}
	protoID := v.Alloc(NewObj(v.Realm.ObjectProto, ObjOrdinary))
	v.Heap.Get(protoID).Props.Set(v.Names.Constructor, ObjValue(id), PropWritable|PropConfigurable)
	fnObj := v.Heap.Get(id)
	v.Heap.ownProps(fnObj)
	fnObj.Props.Set(v.Names.Prototype, ObjValue(protoID), PropWritable)
	return ObjValue(protoID), true
}

// getObjProp reads key from object id; a throwing getter reads as undefined.
// readGetter runs getter g for a read of key on receiver, recording it in
// getterRead while it runs. A built-in accessor's companion read under a key
// other than its own answers as psychoscript's companion_value does: with the
// built-in getter of that key on receiver's chain, or the accessor error.
func (v *Vm) readGetter(g Id, key Atom, receiver Value) Res {
	// A super read names its base in the error.
	shown := receiver
	if v.superRead {
		shown, v.superRead = ObjValue(v.superReadBase), false
	}

	// A companion under another key defers to the getter that key names. A
	// restricted half (Function.prototype's caller and arguments) throws its
	// own error under any key, as accessor_read checks is_restricted before
	// is_companion (accessors.rs 140-146).
	obj := v.Heap.Get(g)
	if obj.Flags&(FlagCompanion|FlagRestricted) == FlagCompanion {
		nd := obj.Native()
		switch {
		case receiver.Kind == KindSym:
			return v.symbolCompanion(receiver, key)
		case nd != nil && !v.getterNamed(nd.Name, key):
			own := v.builtinGetter(receiver, key)
			if own == NoID {
				return v.companionIncompatible(key, shown)
			}
			g = own
		case v.copiedDescription(receiver, key):
			return v.companionIncompatible(key, shown)
		}
	}

	// A program getter a native call already read answers from its memo.
	memo := v.reads.on && obj.Kind != ObjNative && !v.callingKey(key)
	if memo {
		for _, e := range v.reads.table[v.reads.base:] {
			if e.key == key && v.SameValue(e.receiver, receiver) {
				return Ok(e.val)
			}
		}
	}

	// Run the getter as the read's. A native getter runs as Call would run
	// it, without Call's two result copies, unless a host's call must first
	// declare a safe depth.
	prev := v.getterRead
	v.getterRead = g
	var r Res
	if o := v.Heap.Get(g); o.Kind == ObjNative && (!v.gc.host || v.nativeDepth != 0) {
		nd := o.Native()
		if nd.Fast != nil {
			if nd.Fast(v, receiver, nil, &v.fastOut) {
				v.getterRead = prev
				return Ok(v.fastOut)
			}
		}
		r = v.callNativeUncounted(nd, g, receiver, nil)
	} else {
		r = v.Call(ObjValue(g), receiver, nil)
	}
	v.getterRead = prev

	// Record what the getter gave for the rest of the native call.
	if memo && !r.IsErr {
		v.reads.table = append(v.reads.table, readEntry{receiver: receiver, key: key, val: r.Value})
	}
	return r
}

// getterReads memoizes the program getters a native call reads, as
// psychoscript's rerun_native gives each restartable native call its own
// reads table (conversion.rs 1444-1475) and program_read answers a repeated
// (receiver, key) read from it (accessors.rs 155-180): within one call a
// program getter runs once per receiver and key. A native entered from
// bytecode or as a callback opens a fresh frame of the table at base; one a
// conversion calls (ToPrimitive's methods) shares its caller's frame, as
// psychoscript runs it inline. Program code runs with the memo off, so its
// own reads never see a frame.
type getterReads struct {
	// table holds the reads of every open frame; a frame owns table[base:].
	table []readEntry
	// base is the start of the innermost native call's frame.
	base int
	// readsFlags holds the two flags program code clears on entry and
	// restores on exit, together so one two byte copy saves them.
	readsFlags
}

// readsFlags is the part of the reads memo state program code switches off.
type readsFlags struct {
	// on is set while a native call, not program code, runs.
	on bool
	// share marks the next native entry as a conversion's, which keeps
	// its caller's frame; callShared sets it and the entry clears it.
	share bool
}

// callingKey reports whether key is one psychoscript reads only by calling
// its program getter (get_calling, get_stepping, has_program_getter): the
// iteration, thenable, primitive conversion and toJSON methods, which no
// reads table remembers.
func (v *Vm) callingKey(key Atom) bool {
	switch key {
	case SymIterator, SymAsyncIterator, SymToPrimitive, v.Names.Next, v.Names.Return, v.Names.Then, v.Names.ToJSON:
		return true
	}
	return false
}

// getCalling is getProp as psychoscript's get_calling reads: a program
// getter runs on every read, outside the reads memo.
func (v *Vm) getCalling(id Id, key Atom, receiver Value) Res {
	// Read with the memo off, then restore it.
	on := v.reads.on
	v.reads.on = false
	r := v.getProp(id, key, receiver)
	v.reads.on = on
	return r
}

// GetCalling is Get as psychoscript's get_calling reads, for an iterator
// result's done and value: a program getter runs on every read.
func (v *Vm) GetCalling(id Id, key Atom) (Value, error) {
	r := v.getCalling(id, key, ObjValue(id))
	if r.IsErr {
		return UndefValue(), v.Throw(r.Err)
	}
	return r.Value, nil
}

// GetCallingValue is GetCalling for any value, as psychoscript's
// get_calling_value: a primitive reads through its realm prototype with
// itself as the receiver, so a program getter there runs with the
// primitive as this. A nullish value or a primitive whose prototype is
// not installed reads undefined.
func (v *Vm) GetCallingValue(val Value, key Atom) (Value, error) {
	// Objects read their own chain; primitives start at their prototype.
	id := val.Obj()
	if val.Kind != KindObj {
		id = v.ProtoOf(val)
		if id == NoID {
			return UndefValue(), nil
		}
	}
	r := v.getCalling(id, key, val)
	if r.IsErr {
		return UndefValue(), v.Throw(r.Err)
	}
	return r.Value, nil
}

// ProgramReads marks the running built-in's reads as program code's, as
// psychoscript reads in its bytecode walks and frames (the JSON walks,
// Object.assign, values and entries): every program getter read runs, with
// no memo, for the rest of the call.
func (v *Vm) ProgramReads() {
	v.reads.on = false
}

// readEntry is one program getter read: what it gave for key on receiver.
type readEntry struct {
	receiver Value
	key      Atom
	val      Value
}

// readsMark is the reads memo state a native call restores on return.
type readsMark struct {
	base      int
	on, share bool
}

// openReads starts a native call's frame of the reads memo, unless the call
// is a conversion's sharing its caller's, and returns the enclosing state
// for closeReads.
func (v *Vm) openReads() readsMark {
	// A conversion's native keeps the caller's frame; others start one.
	outer := readsMark{base: v.reads.base, on: v.reads.on, share: v.reads.share}
	if v.reads.share {
		v.reads.share = false
		return outer
	}
	v.reads.base = len(v.reads.table)
	v.reads.on = true
	return outer
}

// closeReads drops the frame openReads started, if it started one, and
// restores outer. The truncated entries are dead: the root scan marks only
// table[:len].
func (v *Vm) closeReads(outer readsMark) {
	if !outer.share {
		v.reads.table = v.reads.table[:v.reads.base]
		v.reads.base = outer.base
	}
	v.reads.on = outer.on
}

// callShared is CallCounted for a conversion's method call: a native callee
// shares the caller's reads frame, as psychoscript's conversions call a
// native method inline on the running call's reads table.
func (v *Vm) callShared(f Value, this Value, args []Value) Res {
	v.reads.share = true
	r := v.CallCounted(f, this, args)
	v.reads.share = false
	return r
}

// companionIncompatible is psychoscript's accessor_error for a companion
// read that finds no built-in getter for its receiver.
func (v *Vm) companionIncompatible(key Atom, shown Value) Res {
	return ErrRes(v.TypeError(".prototype." + v.keyText(key) + " called on incompatible receiver " + v.DescribeValue(shown) + "."))
}

// symbolCompanion answers a companion read on a symbol as psychoscript's
// symbol member read does (ops.rs 107-117): companion_value gives the
// symbol's description for description whatever companion holds the key,
// and any other key fails with accessor_error against Symbol.prototype.
func (v *Vm) symbolCompanion(receiver Value, key Atom) Res {
	if v.Atoms.Text(key) == "description" {
		return Ok(v.StrVal(v.Atoms.Text(Atom(receiver.Sym()))))
	}
	return v.companionIncompatible(key, ObjValue(v.Realm.SymbolProto))
}

// copiedDescription reports whether an object receiver finds key
// "description" on an object before Symbol.prototype: a copy of the symbol
// getter, which psychoscript's symbol_accessor refuses so the read fails
// with accessor_error (accessors.rs 184-203, builtins/mod.rs 803-806).
func (v *Vm) copiedDescription(receiver Value, key Atom) bool {
	if receiver.Kind != KindObj || v.Atoms.Text(key) != "description" {
		return false
	}
	for cur := receiver.Obj(); cur != NoID; cur = v.Heap.Get(cur).Proto {
		if cur == v.Realm.SymbolProto {
			return false
		}
		if _, ok := v.Heap.Get(cur).Props.Get(key); ok {
			return true
		}
	}
	return false
}

// getterNamed reports whether name is a built-in getter's for key: "get
// size", or "get [Symbol.toStringTag]" for a symbol.
func (v *Vm) getterNamed(name string, key Atom) bool {
	of, ok := strings.CutPrefix(name, "get ")
	if ok && v.Atoms.IsSymbol(key) {
		if of, ok = strings.CutSuffix(of, "]"); ok {
			of, ok = strings.CutPrefix(of, "[")
		}
	}
	return ok && of == v.Atoms.Text(key)
}

// builtinGetter finds the native getter named for key that an accessor on
// receiver's prototype chain holds.
func (v *Vm) builtinGetter(receiver Value, key Atom) Id {
	if receiver.Kind != KindObj {
		return NoID
	}
	for cur := receiver.Obj(); cur != NoID; cur = v.Heap.Get(cur).Proto {
		p, ok := v.Heap.Get(cur).Props.Get(key)
		if !ok || !p.IsAccessor() {
			continue
		}
		if g, ok := callableHalf(v.Heap.Getter(p)); ok {
			if nd := v.Heap.Get(g.Obj()).Native(); nd != nil && v.getterNamed(nd.Name, key) {
				return g.Obj()
			}
		}
	}
	return NoID
}

func (v *Vm) getObjProp(id Id, key Atom) Value {
	r := v.getProp(id, key, ObjValue(id))
	if r.IsErr {
		return UndefValue()
	}
	return r.Value
}

// setProp writes key on object id as an assignment does, under
// psychoscript's rules (ops.rs set_obj_computed): a frozen object refuses
// every write, a read-only own property refuses its write, an accessor
// without a setter refuses the write wherever on the chain it is found, an
// inherited read-only data property is shadowed, and a non-extensible object
// refuses a new property, and a promise refuses a member it does not have.
// Each refusal is a TypeError.
func (v *Vm) setProp(id Id, key Atom, val Value) Res {
	// Writing a protector slot clears the array-iteration protector.
	v.guard(id, key)

	// A promise takes no member it does not have: a missing await. Whatever
	// takes the write, val may now be held by id.
	obj := v.Heap.Get(id)
	if obj.Kind == ObjPromise && !v.hasProperty(id, key) {
		return ErrRes(v.unawaited())
	}
	if obj.Kind == ObjNamespace {
		return ErrRes(v.TypeError("Only data fields may be assigned."))
	}
	if obj.Kind == ObjProxy {
		r, _ := v.setFor(id, key, val, ObjValue(id))
		return r
	}
	v.markContained(val)
	flags := obj.Flags

	// A typed array stores every index write as an element, or drops it
	// out of range after converting the value; it has no element at any
	// other numeric key, so a write there does nothing.
	if b := typedView(obj); b != nil {
		if idx, ok := v.typedIndex(key); ok {
			if errVal := v.typedSet(id, b, idx, val); errVal != nil {
				return ErrRes(*errVal)
			}
			return Ok(val)
		}
		if v.canonicalNumeric(key) {
			return Ok(val)
		}
	}

	// Arrays keep their elements and length out of the property table.
	if obj.Kind == ObjArray {
		if key == v.Names.Length {
			if flags&FlagFrozen != 0 {
				return ErrRes(v.readOnlyError(key))
			}
			return v.setArrayLength(id, val)
		}
		if idx, ok := v.Atoms.AtomIndex(key); ok {
			if flags&FlagFrozen != 0 {
				return ErrRes(v.readOnlyError(key))
			}
			if idx < len(obj.Items) && obj.Items[idx].Kind != KindUninit {
				obj.Items[idx] = val
				return Ok(val)
			}
			// A hole or a new element looks at the prototypes first, which may hold a setter.
			if r, ok := v.inheritedWrite(obj.Proto, id, key, val); ok {
				return r
			}
			if flags&FlagNonExtensible != 0 {
				return ErrRes(v.notExtensibleError(key))
			}
			if idx < len(obj.Items) {
				obj.Items[idx] = val
				return Ok(val)
			}

			// A far element, or any past Items once sparse, is a property.
			if flags&FlagSparse != 0 || idx >= v.caps.arrayLen {
				v.sparseSet(id, key, idx, val)
				return Ok(val)
			}
			for len(obj.Items) < idx {
				obj.Items = v.Heap.AppendItems(obj.Items, Value{Kind: KindUninit})
			}
			if idx == len(obj.Items) {
				obj.Items = v.Heap.AppendItems(obj.Items, val)
			} else {
				obj.Items[idx] = val
			}
			return Ok(val)
		}
	}

	// An arguments object's item slot takes the write, present or a hole,
	// whatever property a definition moved out of it (ops.rs set_obj).
	if idx, ok := v.argItem(obj, key); ok {
		if flags&FlagFrozen != 0 {
			return ErrRes(v.readOnlyError(key))
		}
		if obj.Items[idx].Kind == KindUninit && flags&FlagNonExtensible != 0 {
			return ErrRes(v.notExtensibleError(key))
		}
		obj.Items[idx] = val
		return Ok(val)
	}

	// A function's name and length refuse every write, as psychoscript's
	// set_obj_computed does, whatever own property holds them, and so do a
	// String wrapper's length and units.
	if _, fixed := v.wrapperSlot(obj, key); fixed || v.fixedFunctionKey(obj, key) {
		return ErrRes(v.readOnlyError(key))
	}

	// An extensible ordinary object at a shared shape with a cached
	// transition on key lacks key, since a shape's key sequence has no
	// repeats, and while no object has held an accessor named key and no
	// Proxy is above obj no prototype takes the write: add it along the
	// transition, skipping the own lookup, the chain walk and the transition
	// search below.
	if obj.Kind == ObjOrdinary && flags&(FlagFrozen|FlagNonExtensible) == 0 && !v.mayBeAccessor(key) &&
		(!v.proxied || v.proxyOnChain(obj.Proto) == NoID) {
		from, n := obj.Props.Shape, len(obj.Props.List)
		if shapes := v.Heap.shapes; int(from) < len(shapes) && shapes[from].nextKey == key && int(shapes[from].keys) == n {
			v.Heap.pushProp(&obj.Props, key, val, PropDefault)
			obj.Props.Shape = shapes[from].next
			return Ok(val)
		}
	}

	// An own property: call its setter or overwrite a writable value.
	if p, ok := obj.Props.Get(key); ok {
		if p.IsAccessor() {
			return v.accessorWrite(p, ObjValue(id), key, val)
		}
		if flags&FlagFrozen != 0 || p.Flags&PropWritable == 0 {
			return ErrRes(v.readOnlyError(key))
		}
		if obj.Props.shared || atomic.LoadUint32(&v.Heap.cloned) != 0 {
			v.Heap.ownProps(obj)
			p, _ = obj.Props.Get(key)
		}
		p.Value = val
		p.Flags &^= PropPendingStack
		return Ok(val)
	}

	// An inherited accessor or a Proxy governs the write; an inherited data
	// property is shadowed.
	if r, ok := v.inheritedWrite(obj.Proto, id, key, val); ok {
		return r
	}
	if flags&FlagNonExtensible != 0 {
		return ErrRes(v.notExtensibleError(key))
	}

	// Add a new own property. An ordinary object moves to the shared shape
	// for its new key sequence, so objects built the same way share inline
	// cache entries; any other object takes a unique shape.
	obj = v.Heap.Get(id)
	from, n := obj.Props.Shape, len(obj.Props.List)
	v.Heap.pushProp(&obj.Props, key, val, PropDefault)
	switch shapes := v.Heap.shapes; {
	case obj.Kind != ObjOrdinary:
		v.reshape(obj)
	case int(from) < len(shapes) && shapes[from].nextKey == key && int(shapes[from].keys) == n:
		obj.Props.Shape = shapes[from].next
	default:
		obj.Props.Shape = v.Heap.addShape(from, n, key)
	}
	return Ok(val)
}

// inheritedWrite runs a write of key on object id that an accessor or a Proxy
// on the chain from proto takes or refuses. It reports false when the chain
// leaves the write to id.
func (v *Vm) inheritedWrite(proto, id Id, key Atom, val Value) (Res, bool) {
	r, end := v.chainWrite(proto, key, val, ObjValue(id))
	return r, end != writeOpen
}

// fixedFunctionKey reports whether key is the name or length of function obj,
// which refuse every write.
func (v *Vm) fixedFunctionKey(obj *Obj, key Atom) bool {
	return (key == v.Names.Name || key == v.Names.Length) && (obj.Kind == ObjClosure || obj.Kind == ObjNative || obj.Kind == ObjBound)
}

// noteAccessor records that an accessor property named key was made: it
// sets key's bit in accessorKeys, and one named by an array index sets
// indexAccessors, which sends array hole and append writes through
// setProp's prototype check.
func (v *Vm) noteAccessor(key Atom) {
	// Mark the key, growing the set to reach it.
	w := int(key / 64)
	for len(v.accessorKeys) <= w {
		v.accessorKeys = append(v.accessorKeys, 0)
	}
	v.accessorKeys[w] |= 1 << (key % 64)

	// Note an index key once.
	if v.indexAccessors {
		return
	}
	if _, ok := v.Atoms.AtomIndex(key); ok {
		v.indexAccessors = true
	}
}

// mayBeAccessor reports whether any object has held an accessor property
// named key in this run; false proves chainAccessor finds none for key.
func (v *Vm) mayBeAccessor(key Atom) bool {
	w := int(key / 64)
	return w < len(v.accessorKeys) && v.accessorKeys[w]&(1<<(key%64)) != 0
}

// chainAccessor is the first property named key on the chain from proto when
// that property is an accessor, or nil, as psychoscript's inherited_accessor
// and primitive_accessor find it.
func (v *Vm) chainAccessor(proto Id, key Atom) *Prop {
	for cur := proto; cur != NoID && int(cur) < v.Heap.Len(); cur = v.Heap.Get(cur).Proto {
		p, ok := v.Heap.Get(cur).Props.Get(key)
		if !ok {
			continue
		}
		if !p.IsAccessor() {
			return nil
		}
		return p
	}
	return nil
}

// accessorWrite calls accessor p's setter with receiver recv, or refuses the
// write when p has only a getter.
func (v *Vm) accessorWrite(p *Prop, recv Value, key Atom, val Value) Res {
	r, _ := v.writeAccessor(p, recv, key, val)
	return r
}

// writeAccessor is accessorWrite telling a refusal from what a setter threw.
func (v *Vm) writeAccessor(p *Prop, recv Value, key Atom, val Value) (Res, writeEnd) {
	// Without a setter only a payload slot can take the write.
	setter, ok := callableHalf(v.Heap.Setter(p))
	if !ok {
		// A payload slot behind the getter takes the write; this is off the
		// path of every ordinary write, which never reaches a getter-only
		// accessor.
		if recv.Kind == KindObj {
			if slot, isSlot := v.Heap.Get(recv.Obj()).Data().(SlotWritten); isSlot {
				if handled, err := slot.JSSetSlot(v, key, val); handled {
					if err != nil {
						return ErrRes(v.ErrorValue(err)), writeDone
					}
					return Ok(val), writeDone
				}
			}
		}
		return ErrRes(v.onlyGetterError(recv, key)), writeRefused
	}
	if r := v.Call(setter, recv, []Value{val}); r.IsErr {
		return r, writeDone
	}
	return Ok(val), writeDone
}

// primitiveWrite writes key on primitive recv as psychoscript's set_computed
// does: only an accessor its prototype chain has first takes the write, with
// recv as this; any other write fails as primitiveWriteError reports.
func (v *Vm) primitiveWrite(recv Value, key Atom, val Value) Res {
	if p := v.primitiveAccessor(recv, key); p != nil {
		return v.accessorWrite(p, recv, key, val)
	}
	return ErrRes(v.primitiveWriteError(recv, key))
}

// primitiveWritable checks primitive recv as the target of an update of key
// before the update reads it, as psychoscript's check_writable does: a setter
// on its chain accepts; a getter without one, or no accessor, fails as the
// write would, so the getter never runs.
func (v *Vm) primitiveWritable(recv Value, key Atom) *Value {
	p := v.primitiveAccessor(recv, key)
	if p == nil {
		e := v.primitiveWriteError(recv, key)
		return &e
	}
	if _, ok := callableHalf(v.Heap.Setter(p)); !ok {
		e := v.onlyGetterError(recv, key)
		return &e
	}
	return nil
}

// primitiveAccessor is the program accessor named key that primitive recv's
// prototype chain has first, or nil for a nullish recv or a string's own
// length or index, which are data. A built-in accessor, such as
// Symbol.prototype.description, is nil too: psychoscript keeps those as
// placeholder properties, not accessors (builtins/mod.rs accessors), so a
// primitive's write never reaches them.
func (v *Vm) primitiveAccessor(recv Value, key Atom) *Prop {
	// Find the first property named key on the chain of recv's prototype.
	if recv.IsNullish() || recv.Kind == KindUninit || v.isStringData(recv, key) {
		return nil
	}
	proto := v.ProtoOf(recv)
	if proto == NoID {
		return nil
	}
	p := v.chainAccessor(proto, key)
	if p == nil || !v.programHalf(v.Heap.Getter(p)) && !v.programHalf(v.Heap.Setter(p)) {
		return nil
	}
	return p
}

// programHalf reports whether accessor half h is a function the program
// made rather than a native.
func (v *Vm) programHalf(h *Value) bool {
	return h != nil && h.Kind == KindObj && v.Heap.Get(h.Obj()).Kind != ObjNative
}

// DefineLiteral defines key on the object literal id as an enumerable,
// writable, configurable data property, as CreateDataProperty does: it never
// consults the prototype chain, so an inherited setter does not run, and a
// repeated key replaces the earlier one. A fresh literal is ordinary and
// extensible; any other object takes the general write.
func (v *Vm) DefineLiteral(id Id, key Atom, val Value) {
	v.defineLiteral(id, key, &val)
}

// defineLiteral is DefineLiteral reading the value through val, which may
// point into the operand stack: it is read before anything can change the
// stack.
func (v *Vm) defineLiteral(id Id, key Atom, val *Value) {
	// Only a fresh literal's object takes the define path below.
	obj := v.Heap.Get(id)
	if obj.Kind != ObjOrdinary || obj.Flags&(FlagFrozen|FlagNonExtensible) != 0 {
		v.setProp(id, key, *val)
		return
	}
	v.markContained(*val)

	// A cached transition from the object's shared shape on key proves key
	// absent: only an add of a missing key creates one, and the shape's key
	// sequence, which the object holds, has no repeats. That skips the scan.
	from, n := obj.Props.Shape, len(obj.Props.List)
	shapes := v.Heap.shapes
	if int(from) < len(shapes) && shapes[from].nextKey == key && int(shapes[from].keys) == n {
		// Write the property straight into a reserved slot, as pushLiteral
		// leaves one per named field, while the list is short enough to need
		// no index; otherwise append through PushNew.
		// Reslicing the field over itself stores no pointer, so the write
		// pays no garbage collector barrier.
		if l := obj.Props.List; !obj.Props.shared && atomic.LoadUint32(&v.Heap.cloned) == 0 && n < cap(l) && n < propIndexMin && obj.Props.index == nil {
			obj.Props.List = obj.Props.List[:n+1]
			p := &obj.Props.List[n]
			p.Value, p.Key, p.Flags, p.acc = *val, key, PropDefault, 0
		} else {
			v.Heap.pushProp(&obj.Props, key, *val, PropDefault)
		}
		obj.Props.Shape = shapes[from].next
		return
	}

	// A repeated key overwrites in place. Replacing an accessor or other
	// attributes changes what inline caches assumed, so the object reshapes.
	if p, ok := obj.Props.Get(key); ok {
		if obj.Props.shared || atomic.LoadUint32(&v.Heap.cloned) != 0 {
			v.Heap.ownProps(obj)
			p, _ = obj.Props.Get(key)
		}
		if p.IsAccessor() || p.Flags != PropDefault {
			p.acc, p.Flags = 0, PropDefault
			v.reshape(obj)
		}
		p.Value = *val
		return
	}

	// Add the key along the shared shape tree, as setProp's add path does.
	v.Heap.pushProp(&obj.Props, key, *val, PropDefault)
	obj.Props.Shape = v.Heap.addShape(from, n, key)
}

// setArrayLength truncates or extends array id to the length val. As
// psychoscript's set_obj_computed does, an object length converts without
// calling program code, and growth past the heap limit ends the run before
// any slot is added.
func (v *Vm) setArrayLength(id Id, val Value) Res {
	// Convert the length to a number and reject anything that is not an integer
	// below 2^32 or that exceeds the array length cap.
	n, errVal := v.builtinNumber(val)
	if errVal != nil {
		return ErrRes(*errVal)
	}
	if n < 0 || n != math.Trunc(n) || n >= 4_294_967_296.0 {
		return ErrRes(v.RangeError("Invalid array length"))
	}
	length := int(n)
	if length > v.caps.arrayLen {
		return ErrRes(v.RangeError("Invalid array length"))
	}

	// Unsparse a sparse array, else truncate or pad the items with uninitialized
	// slots.
	obj := v.Heap.Get(id)
	if obj.Flags&FlagSparse != 0 {
		if !v.unsparse(id, length) {
			return ErrRes(UndefValue())
		}
		return Ok(val)
	}
	if length <= len(obj.Items) {
		obj.Items = obj.Items[:length]
		return Ok(val)
	}

	// Admit the new holes against the heap limit, then charge and add them.
	grown := uint64(length-len(obj.Items)) * elementBytes
	if !v.admitHeap(grown) {
		return ErrRes(UndefValue())
	}
	v.chargeHeap(grown)
	for len(obj.Items) < length {
		obj.Items = v.Heap.AppendItems(obj.Items, Value{Kind: KindUninit})
	}
	return Ok(val)
}

// builtinNumber is ToNumber without calling program code, as psychoscript's
// builtin_number: a Date gives its time value, a namespace NaN, and any
// other object the number of its BuiltinText.
func (v *Vm) builtinNumber(val Value) (float64, *Value) {
	// A primitive converts as usual; a Date and a namespace have fixed numbers.
	if val.Kind != KindObj {
		return v.toNumber(val)
	}
	switch v.Heap.Get(val.Obj()).Kind {
	case ObjDate:
		return v.DateOf(val).Time, nil
	case ObjNamespace:
		return math.NaN(), nil
	}

	// Any other object converts its fixed text, "[object Tag]" without the
	// bytes built-in.
	if v.BuiltinText == nil {
		return math.NaN(), nil
	}
	s, err := v.BuiltinText(v, val)
	if err != nil {
		e := v.ErrorValue(err)
		return math.NaN(), &e
	}
	return v.toNumber(v.StrVal(s))
}

// deleteObjProp deletes own property key of object id, as psychoscript's
// delete does: a missing key deletes fine, and a property that cannot be
// deleted (non-configurable, on a sealed or frozen object, or an array's
// length) throws a TypeError.
func (v *Vm) deleteObjProp(id Id, key Atom) Res {
	// Deleting a protector slot clears the array-iteration protector.
	v.guard(id, key)

	// A sealed or frozen object keeps all its properties.
	obj := v.Heap.Get(id)
	if obj.Kind == ObjNamespace {
		return ErrRes(v.InvalidData("Only data fields may be deleted."))
	}
	if obj.Kind == ObjProxy {
		return v.proxyDelete(obj.Proxy(), key)
	}
	fixed := obj.Flags&(FlagFrozen|FlagSealed) != 0

	// An element of a typed array view, and an array's length, cannot be deleted. An array element
	// is cleared to a hole unless the array is sealed or frozen.
	if b := typedView(obj); b != nil {
		if idx, ok := v.typedIndex(key); ok && idx < b.Len {
			return ErrRes(v.cannotDeleteError(key))
		}
	}
	if obj.Kind == ObjArray {
		if key == v.Names.Length {
			return ErrRes(v.cannotDeleteError(key))
		}
		if idx, ok := v.Atoms.AtomIndex(key); ok && idx < len(obj.Items) {
			if fixed {
				return ErrRes(v.cannotDeleteError(key))
			}
			obj.Items[idx] = Value{Kind: KindUninit}
			return Ok(BoolValue(true))
		}
	}

	// An arguments object's present item is cleared to a hole, uncovering
	// any property a definition moved out of it; a hole deletes the property.
	if idx, ok := v.argItem(obj, key); ok && obj.Items[idx].Kind != KindUninit {
		if fixed {
			return ErrRes(v.cannotDeleteError(key))
		}
		obj.Items[idx] = Value{Kind: KindUninit}
		return Ok(BoolValue(true))
	}

	// A String wrapper keeps its length and units.
	if _, ok := v.wrapperSlot(obj, key); ok {
		return ErrRes(v.cannotDeleteError(key))
	}

	// A missing own property deletes fine, and it may be a function's virtual name or length.
	p, ok := obj.Props.Get(key)
	if !ok {
		// A function's virtual name or length is deleted by its flag.
		if _, virtual := v.funcVirtual(obj, key); virtual {
			if fixed {
				return ErrRes(v.cannotDeleteError(key))
			}
			if key == v.Names.Name {
				obj.Flags |= FlagNameDeleted
			} else {
				obj.Flags |= FlagLengthDeleted
			}
		}
		return Ok(BoolValue(true))
	}

	// An existing property is deleted only when it is configurable on an object that is not fixed.
	if fixed || p.Flags&PropConfigurable == 0 {
		return ErrRes(v.cannotDeleteError(key))
	}
	v.Heap.ownProps(obj)
	if !obj.Props.Delete(key) {
		return ErrRes(v.cannotDeleteError(key))
	}
	v.reshape(obj)
	return Ok(BoolValue(true))
}

// cannotDeleteError is the TypeError for deleting a property that cannot be deleted.
func (v *Vm) cannotDeleteError(key Atom) Value {
	return v.TypeError("Cannot delete property '" + v.Atoms.Text(key) + "'.")
}
