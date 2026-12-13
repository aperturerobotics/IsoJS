// Package reach traces which heap objects, strings, closure cells, and atoms a
// VM run can still reach. Roots lists every reference the VM holds outside its
// heap, and Children lists every reference one object holds.
package reach

import "math"

// Id identifies a heap object.
type Id uint32

// StrId identifies an interned or heap-allocated string.
type StrId uint32

// Atom identifies an interned property key or identifier name.
type Atom uint32

// RefKind discriminates what a reachability walk found.
type RefKind uint8

const (
	// RefObj refers to a heap object by Id.
	RefObj RefKind = iota
	// RefStr refers to a string by StrId.
	RefStr
	// RefCell refers to a closure upvalue cell index.
	RefCell
	// RefAtom refers to an interned atom (property key or name).
	RefAtom
)

// Ref is a single reference discovered during a reachability walk: an object,
// a string, a closure cell, or an atom.
type Ref struct {
	Kind RefKind
	Obj  Id
	Str  StrId
	Cell uint32
	Atom Atom
}

// ObjRef constructs an object reference.
func ObjRef(id Id) Ref { return Ref{Kind: RefObj, Obj: id} }

// StrRef constructs a string reference.
func StrRef(id StrId) Ref { return Ref{Kind: RefStr, Str: id} }

// CellRef constructs a closure cell reference.
func CellRef(cell uint32) Ref { return Ref{Kind: RefCell, Cell: cell} }

// AtomRef constructs an atom reference.
func AtomRef(a Atom) Ref { return Ref{Kind: RefAtom, Atom: a} }

// ValueKind identifies the runtime representation of a Value.
type ValueKind uint8

const (
	ValOther ValueKind = iota
	ValObj
	ValBig
	ValStr
)

// Value represents a VM runtime value for reachability tracing.
type Value struct {
	Kind      ValueKind
	Obj       Id
	Str       StrId
	BigOnHeap bool
}

// ObjValue constructs a Value holding a heap object.
func ObjValue(id Id) Value { return Value{Kind: ValObj, Obj: id} }

// BigValue constructs a Value holding a BigInt, indicating whether it is stored on the heap.
func BigValue(id Id, onHeap bool) Value { return Value{Kind: ValBig, Obj: id, BigOnHeap: onHeap} }

// StrValue constructs a Value holding a string.
func StrValue(id StrId) Value { return Value{Kind: ValStr, Str: id} }

// Slot is a VM stack slot holding raw bits (which may encode a cell index) and its decoded Value.
type Slot struct {
	Raw   uint64
	Value Value
}

// HasCellIndex reports whether the raw slot bits fit in a uint32 cell index.
func (s Slot) HasCellIndex() bool {
	return s.Raw <= math.MaxUint32
}

// Outcome represents a settled Result<Value, Value>.
type Outcome struct {
	Ok    bool
	Value Value
}

// FrameKind classifies a VM call frame.
type FrameKind uint8

const (
	FrameNormal FrameKind = iota
	FrameGenerator
)

// ResumeKind classifies how a generator frame resumes.
type ResumeKind uint8

const (
	ResumeNormal ResumeKind = iota
	ResumeCollect
)

// Frame is an active VM call frame.
type Frame struct {
	Extra     []Value
	Upvals    []uint32
	Kind      FrameKind
	Generator Id
	Resume    ResumeKind
	Collect   Id
}

// SavedFrame stores a suspended coroutine or generator execution state.
type SavedFrame struct {
	Frame *Frame
	Above []Frame
	Stack []Slot
}

// GenStateKind classifies a generator's lifecycle state.
type GenStateKind uint8

const (
	GenDone GenStateKind = iota
	GenSuspended
	GenRunning
)

// GenState holds the execution state of a generator or async generator.
type GenState struct {
	Kind  GenStateKind
	Saved *SavedFrame
}

// ReactionKind classifies a promise reaction record.
type ReactionKind uint8

const (
	ReactionThen ReactionKind = iota
	ReactionAwait
	ReactionProgram
	ReactionCross
	ReactionResolve
	ReactionComb
	ReactionFinally
	ReactionRestore
	ReactionAwaitGen
	ReactionGenReturn
	ReactionFromSync
)

// Reaction is a pending reaction attached to a promise or job.
type Reaction struct {
	Kind    ReactionKind
	OnFul   Value
	OnRej   Value
	Cleanup Value
	Derived Id
	Target  Id
	Close   *Id
	Outcome Outcome
}

// JobKind classifies a microtask job in the VM queue.
type JobKind uint8

const (
	JobReaction JobKind = iota
	JobThenable
)

// Job is a queued promise microtask.
type Job struct {
	Kind     JobKind
	Reaction Reaction
	Outcome  Outcome
	Promise  Id
	Thenable Value
	Then     Value
}

// Coroutine represents a VM coroutine with an optional saved frame and promise.
type Coroutine struct {
	Saved   *SavedFrame
	Promise *Id
}

// ConvertKind classifies a pending host conversion request.
type ConvertKind uint8

const (
	ConvertOne ConvertKind = iota
	ConvertList
	ConvertRead
)

// ConvertRequest represents an in-flight value conversion request.
type ConvertRequest struct {
	Kind   ConvertKind
	One    Value
	Values []Value
	Reads  []Value
}

// ReadEntry is a cached property read entry.
type ReadEntry struct {
	Receiver Value
	Value    Value
}

// ReadCache tracks cached and missing property reads.
type ReadCache struct {
	Table   []ReadEntry
	Missing []Value
}

// OpenedNext holds an active iterator object and its next method.
type OpenedNext struct {
	Iter Id
	Next Value
}

// HostQueuedKind classifies a queued host call or work item.
type HostQueuedKind uint8

const (
	QueuedCall HostQueuedKind = iota
	QueuedWork
)

// HostQueued represents a queued host call or background work item.
type HostQueued struct {
	Kind    HostQueuedKind
	Primary Id
	Promise Id
}

// HostState holds references tracked by the VM's host bridge.
type HostState struct {
	Queued         []HostQueued
	TaskTags       []Id
	CallPromises   []Id
	RestartIds     []Id
	Suggestions    []Id
	PromiseLike    *Id
	Unhandled      []UnhandledRejection
	ModulesLoaded  []Value
	Namespaces     []Value
	HostNamespaces []Atom
}

// UnhandledRejection pairs a rejected promise Id with its rejection reason.
type UnhandledRejection struct {
	Promise Id
	Reason  Value
}

// SessionState holds exported values for an active session.
type SessionState struct {
	Exports []Value
}

// GlobalEntry binds an atom key to a global Value.
type GlobalEntry struct {
	Key   Atom
	Value Value
}

// Proto represents a compiled function prototype's metadata and referenced atoms.
type Proto struct {
	HasPositions bool
	Source       uint32
	Atoms        []Atom
}

// TemplateSite holds cooked and raw string values for a tagged template literal.
type TemplateSite struct {
	Cooked []*Value
	Raw    []Value
}

// StdProtos holds lazily constructed built-in realm prototypes.
type StdProtos struct {
	RegExp         Id
	Date           Id
	Uint8          Id
	Buffer         Id
	TextEncoder    Id
	TextDecoder    Id
	WeakMap        Id
	WeakSet        Id
	IteratorHelper Id
	URIError       Id
	URL            Id
	Params         Id
	Headers        Id
	ArrayBuffer    Id
	DataView       Id
	BigInt         Id
	Crypto         Id
	Typed          []Id
}

// VM holds all root references outside the object heap.
type VM struct {
	Stack           []Slot
	Frames          []Frame
	Globals         []Value
	Session         *SessionState
	Live            []Value
	Lends           []Id
	GlobalMap       []GlobalEntry
	GlobalNames     []Atom
	ResolvedGlobals []Atom
	Protos          []Proto
	Consts          []Value
	Templates       []TemplateSite
	Std             StdProtos
	TemplateObjs    []*Id
	Jobs            []Job
	Inbox           []Id
	Coroutines      []Coroutine
	Replay          []Value
	ConvertReq      *ConvertRequest
	Reads           ReadCache
	OpenedNext      *OpenedNext
	Host            HostState
	Outcome         *Outcome
}

// Prop is an own property entry on a heap object.
type Prop struct {
	Key   Atom
	Value Value
}

// MapSlot is an optional key-value slot in a Map, Set, WeakMap, or WeakSet table.
type MapSlot struct {
	Occupied bool
	Key      Value
	Value    Value
}

// ObjKind classifies a heap object's internal representation.
type ObjKind uint8

const (
	KindOrdinary ObjKind = iota
	KindArray
	KindArguments
	KindListIter
	KindMap
	KindSet
	KindWeakMap
	KindWeakSet
	KindError
	KindRegExp
	KindDate
	KindTextDecoder
	KindHeaders
	KindBigInt
	KindStrIter
	KindBytes
	KindStorage
	KindHostItems
	KindNamespace
	KindClosure
	KindNative
	KindBound
	KindPromise
	KindGenerator
	KindArrayIter
	KindMapIter
	KindExoticIter
	KindResolvers
	KindCross
	KindCombinator
	KindIterHelper
	KindURL
	KindSearchParams
	KindAsyncGenerator
	KindAccessor
	KindAsyncFromSync
)

// HelperOpKind classifies an iterator helper operation.
type HelperOpKind uint8

const (
	HelperWrap HelperOpKind = iota
	HelperTake
	HelperDrop
	HelperMap
	HelperFilter
	HelperFlatMap
)

// IterHelperData holds references for an iterator helper object.
type IterHelperData struct {
	Iter     Value
	Next     Value
	Site     Value
	Op       HelperOpKind
	Fn       Value
	HasInner bool
	InnerA   Value
	InnerB   Value
}

// PromiseStateKind classifies a Promise's settlement state.
type PromiseStateKind uint8

const (
	PromisePending PromiseStateKind = iota
	PromiseFulfilled
	PromiseRejected
)

// PromiseData holds a Promise's state and pending reactions.
type PromiseData struct {
	State     PromiseStateKind
	Result    Value
	Reactions []Reaction
}

// AsyncGenRequest is a queued request on an async generator.
type AsyncGenRequest struct {
	Value   Value
	Promise Id
}

// AsyncGenData holds an async generator's state and request queue.
type AsyncGenData struct {
	State GenState
	Queue []AsyncGenRequest
}

// ClosureData holds references owned by a closure object.
type ClosureData struct {
	This   Value
	Home   Value
	Fields Value
	Upvals []uint32
}

// BoundData holds references owned by a bound function object.
type BoundData struct {
	Target Value
	This   Value
	Args   []Value
}

// CombinatorData holds references owned by a Promise combinator state.
type CombinatorData struct {
	Promise Id
	Values  []Value
}

// NamespaceData holds references owned by a module or host namespace object.
type NamespaceData struct {
	Name   Atom
	IsRoot bool
	Parent Id
}

// Obj represents a heap object whose outgoing references are traced by Head, Bulk, and Children.
type Obj struct {
	Proto *Id
	Props []Prop
	Kind  ObjKind

	// Bulk storage fields used by Array, Arguments, ListIter, Map, Set, WeakMap, WeakSet.
	Items    []Value
	MapSlots []MapSlot

	// Head fields for specialized object kinds.
	StrIterStr    StrId
	BytesStore    Id
	HostItems     [3]Value
	Namespace     NamespaceData
	Closure       ClosureData
	NativeName    Atom
	NativeData    Value
	Bound         BoundData
	Promise       PromiseData
	Generator     GenState
	IterTarget    Id
	ResolversProm Id
	CrossValues   []Value
	Combinator    CombinatorData
	IterHelper    IterHelperData
	URLParams     Id
	SearchURL     *Id
	AsyncGen      AsyncGenData
	AccessorGet   Value
	AccessorSet   Value
	AsyncSyncId   Id
	AsyncSyncNext Value
}
