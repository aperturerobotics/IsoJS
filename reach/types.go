// Package reach traces which heap objects, strings, closure cells, and atoms a
// VM run can still reach. Roots lists every reference the VM holds outside its
// heap, and Children lists every reference one object holds.
package reach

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

// ObjValue constructs a Value holding a heap object.
func ObjValue(id Id) Value { return Value{Kind: ValObj, Obj: id} }

// BigValue constructs a Value holding a BigInt, indicating whether it is stored on the heap.
func BigValue(id Id, onHeap bool) Value { return Value{Kind: ValBig, Obj: id, BigOnHeap: onHeap} }

// StrValue constructs a Value holding a string.
func StrValue(id StrId) Value { return Value{Kind: ValStr, Str: id} }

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

// GenStateKind classifies a generator's lifecycle state.
type GenStateKind uint8

const (
	GenDone GenStateKind = iota
	GenSuspended
	GenRunning
)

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

// JobKind classifies a microtask job in the VM queue.
type JobKind uint8

const (
	JobReaction JobKind = iota
	JobThenable
)

// ConvertKind classifies a pending host conversion request.
type ConvertKind uint8

const (
	ConvertOne ConvertKind = iota
	ConvertList
	ConvertRead
)

// HostQueuedKind classifies a queued host call or work item.
type HostQueuedKind uint8

const (
	QueuedCall HostQueuedKind = iota
	QueuedWork
)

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

// PromiseStateKind classifies a Promise's settlement state.
type PromiseStateKind uint8

const (
	PromisePending PromiseStateKind = iota
	PromiseFulfilled
	PromiseRejected
)
