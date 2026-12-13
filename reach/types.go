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
	// Kind selects which of the other fields the reference holds.
	Kind RefKind
	// Obj is the object of a RefObj reference.
	Obj Id
	// Str is the string of a RefStr reference.
	Str StrId
	// Cell is the cell index of a RefCell reference.
	Cell uint32
	// Atom is the atom of a RefAtom reference.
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
	// ValOther is a value that holds no reference, such as a number or boolean.
	ValOther ValueKind = iota
	// ValObj is an object value.
	ValObj
	// ValBig is a BigInt value.
	ValBig
	// ValStr is a string value.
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
	// FrameNormal is a frame that runs ordinary code.
	FrameNormal FrameKind = iota
	// FrameGenerator is a frame that runs a generator.
	FrameGenerator
)

// ResumeKind classifies how a generator frame resumes.
type ResumeKind uint8

const (
	// ResumeNormal is a frame that resumes where it stopped.
	ResumeNormal ResumeKind = iota
	// ResumeCollect is a frame that resumes by collecting into an object.
	ResumeCollect
)

// GenStateKind classifies a generator's lifecycle state.
type GenStateKind uint8

const (
	// GenDone is a generator that has finished.
	GenDone GenStateKind = iota
	// GenSuspended is a generator waiting to be resumed.
	GenSuspended
	// GenRunning is a generator that is running.
	GenRunning
)

// ReactionKind classifies a promise reaction record.
type ReactionKind uint8

const (
	// ReactionThen is the reaction of a then call.
	ReactionThen ReactionKind = iota
	// ReactionAwait is the reaction that resumes an awaiting function.
	ReactionAwait
	// ReactionProgram is the reaction that settles the program's result.
	ReactionProgram
	// ReactionCross is the reaction that continues a crossing walk once a promise
	// it awaits settles.
	ReactionCross
	// ReactionResolve is the reaction that resolves another promise.
	ReactionResolve
	// ReactionComb is the reaction of a promise combinator.
	ReactionComb
	// ReactionFinally is the reaction of a finally call.
	ReactionFinally
	// ReactionRestore is the reaction that reinstates a saved outcome.
	ReactionRestore
	// ReactionAwaitGen is the reaction that resumes a generator awaiting a value.
	ReactionAwaitGen
	// ReactionGenReturn is the reaction that finishes a generator return.
	ReactionGenReturn
	// ReactionFromSync is the reaction of an async-from-sync iterator.
	ReactionFromSync
)

// JobKind classifies a microtask job in the VM queue.
type JobKind uint8

const (
	// JobReaction is a job that runs a reaction.
	JobReaction JobKind = iota
	// JobThenable is a job that calls a thenable's then method.
	JobThenable
)

// ConvertKind classifies a pending host conversion request.
type ConvertKind uint8

const (
	// ConvertOne is a request to convert one value.
	ConvertOne ConvertKind = iota
	// ConvertList is a request to convert a list of values.
	ConvertList
	// ConvertRead is a request to convert values read from an object.
	ConvertRead
)

// HostQueuedKind classifies a queued host call or work item.
type HostQueuedKind uint8

const (
	// QueuedCall is a queued host call.
	QueuedCall HostQueuedKind = iota
	// QueuedWork is a queued background work item.
	QueuedWork
)

// ObjKind classifies a heap object's internal representation.
type ObjKind uint8

const (
	// KindOrdinary is a plain object.
	KindOrdinary ObjKind = iota
	// KindArray is an array.
	KindArray
	// KindArguments is an arguments object.
	KindArguments
	// KindListIter is an iterator over a list of values.
	KindListIter
	// KindMap is a Map.
	KindMap
	// KindSet is a Set.
	KindSet
	// KindWeakMap is a WeakMap.
	KindWeakMap
	// KindWeakSet is a WeakSet.
	KindWeakSet
	// KindError is an error.
	KindError
	// KindRegExp is a regular expression.
	KindRegExp
	// KindDate is a Date.
	KindDate
	// KindTextDecoder is a text decoder.
	KindTextDecoder
	// KindHeaders is a Headers object.
	KindHeaders
	// KindBigInt is a BigInt held in the heap.
	KindBigInt
	// KindStrIter is a string iterator.
	KindStrIter
	// KindBytes is a byte buffer.
	KindBytes
	// KindStorage is a byte storage object.
	KindStorage
	// KindHostItems is an object whose missing keys are the host's.
	KindHostItems
	// KindNamespace is a namespace object.
	KindNamespace
	// KindClosure is a program function.
	KindClosure
	// KindNative is a function implemented in Go.
	KindNative
	// KindBound is a bound function.
	KindBound
	// KindPromise is a promise.
	KindPromise
	// KindGenerator is a generator.
	KindGenerator
	// KindArrayIter is an array iterator.
	KindArrayIter
	// KindMapIter is a Map or Set iterator.
	KindMapIter
	// KindExoticIter is an iterator of an exotic object.
	KindExoticIter
	// KindResolvers is the shared state of a promise's resolve and reject pair.
	KindResolvers
	// KindCross is the resumable walk that carries a result to the host.
	KindCross
	// KindCombinator is the state of a promise combinator.
	KindCombinator
	// KindIterHelper is an iterator helper.
	KindIterHelper
	// KindURL is a URL.
	KindURL
	// KindSearchParams is a URL search params object.
	KindSearchParams
	// KindAsyncGenerator is an async generator.
	KindAsyncGenerator
	// KindAccessor is a getter and setter pair.
	KindAccessor
	// KindAsyncFromSync is an async iterator adapting a synchronous one.
	KindAsyncFromSync
)

// HelperOpKind classifies an iterator helper operation.
type HelperOpKind uint8

const (
	// HelperWrap is a helper that wraps an iterator unchanged.
	HelperWrap HelperOpKind = iota
	// HelperTake is a take helper.
	HelperTake
	// HelperDrop is a drop helper.
	HelperDrop
	// HelperMap is a map helper.
	HelperMap
	// HelperFilter is a filter helper.
	HelperFilter
	// HelperFlatMap is a flatMap helper.
	HelperFlatMap
)

// PromiseStateKind classifies a Promise's settlement state.
type PromiseStateKind uint8

const (
	// PromisePending is a promise that is not settled.
	PromisePending PromiseStateKind = iota
	// PromiseFulfilled is a promise that settled with a value.
	PromiseFulfilled
	// PromiseRejected is a promise that settled with a reason.
	PromiseRejected
)
