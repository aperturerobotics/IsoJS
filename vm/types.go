// Package vm implements the Isojs stack virtual machine: frames, calls,
// exceptions, generators, coroutines, suspension, and the microtask driver.
package vm

import (
	"math"
	"math/big"
	"strings"
	"time"
	"unicode/utf16"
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

// Value represents a dynamically typed JavaScript value.
type Value struct {
	Kind ValueKind
	Bool bool
	Num  float64
	Str  StrID
	Obj  Id
	Sym  uint32
	// Big carries a host-created BigInt (see BigVal); nil for BigInts the VM
	// interned on its heap, which are referenced by Obj instead.
	Big *BigNum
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
func StrValue(s StrID) Value { return Value{Kind: KindStr, Str: s} }

// ObjValue constructs an object Value referencing a heap Id.
func ObjValue(id Id) Value { return Value{Kind: KindObj, Obj: id} }

// BigValue constructs a BigInt Value referencing an interned BigInt heap Id.
func BigValue(id Id) Value { return Value{Kind: KindBig, Obj: id} }

// SymValue constructs a Symbol Value.
func SymValue(s uint32) Value { return Value{Kind: KindSym, Sym: s} }

// Slot is a stack/cell storage slot holding a Value.
type Slot = Value

// Res represents the outcome of a VM operation that returns either a Value or a thrown Value.
type Res struct {
	Value Value
	Err   Value
	IsErr bool
}

// Ok constructs a successful Res carrying v.
func Ok(v Value) Res { return Res{Value: v} }

// ErrRes constructs an error Res carrying the thrown value e.
func ErrRes(e Value) Res { return Res{Err: e, IsErr: true} }

// StrEntry stores a string's text or a lazy cons-string rope of two StrIDs.
type StrEntry struct {
	Text    string
	Left    StrID
	Right   StrID
	ByteLen int
	IsRope  bool
	Builder bool
}

// Strings manages interned atoms and allocated string buffers for a VM.
type Strings struct {
	Bufs     []StrEntry
	AtomStrs []StrID
	Interned map[string]Atom
	Freed    int
}

// NewStrings initializes an empty string table.
func NewStrings() Strings {
	return Strings{
		Interned: make(map[string]Atom),
	}
}

// Intern returns the Atom for s, allocating a new string entry if needed.
func (st *Strings) Intern(s string) Atom {
	// Return the existing atom if this string was already interned.
	if st.Interned == nil {
		st.Interned = make(map[string]Atom)
	}
	if a, ok := st.Interned[s]; ok {
		return a
	}
	sid := StrID(len(st.Bufs))
	st.Bufs = append(st.Bufs, StrEntry{Text: s, ByteLen: len(s)})
	a := Atom(len(st.AtomStrs))
	st.AtomStrs = append(st.AtomStrs, sid)
	st.Interned[s] = a
	return a
}

// Alloc allocates a new string buffer for s and returns its StrID.
func (st *Strings) Alloc(s string) StrID {
	sid := StrID(len(st.Bufs))
	st.Bufs = append(st.Bufs, StrEntry{Text: s, ByteLen: len(s)})
	return sid
}

// ConcatPair concatenates two StrIDs in O(1) time using an immutable cons-string rope
// for strings larger than 32 bytes, flattening lazily on first Get.
func (st *Strings) ConcatPair(a, b StrID) StrID {
	if int(a) >= len(st.Bufs) {
		return b
	}
	if int(b) >= len(st.Bufs) {
		return a
	}
	ea := &st.Bufs[a]
	eb := &st.Bufs[b]
	la := ea.ByteLen
	if !ea.IsRope {
		la = len(ea.Text)
	}
	lb := eb.ByteLen
	if !eb.IsRope {
		lb = len(eb.Text)
	}
	if la == 0 {
		return b
	}
	if lb == 0 {
		return a
	}
	total := la + lb
	if !ea.IsRope && !eb.IsRope && total <= 32 {
		return st.Alloc(ea.Text + eb.Text)
	}
	sid := StrID(len(st.Bufs))
	st.Bufs = append(st.Bufs, StrEntry{Left: a, Right: b, ByteLen: total, IsRope: true})
	return sid
}

// Get returns the text of string buffer id, lazily flattening ropes once.
func (st *Strings) Get(id StrID) string {
	if int(id) >= len(st.Bufs) {
		return ""
	}
	e := &st.Bufs[id]
	if !e.IsRope {
		return e.Text
	}
	var sb strings.Builder
	sb.Grow(e.ByteLen)
	stack := make([]StrID, 0, 32)
	stack = append(stack, id)
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		ce := &st.Bufs[cur]
		if !ce.IsRope {
			sb.WriteString(ce.Text)
			continue
		}
		stack = append(stack, ce.Right, ce.Left)
	}
	flat := sb.String()
	e.Text = flat
	e.IsRope = false
	return flat
}

// Text returns the text of interned atom a.
func (st *Strings) Text(a Atom) string {
	if int(a) >= len(st.AtomStrs) {
		return ""
	}
	return st.Get(st.AtomStrs[a])
}

// AtomStr returns the StrID backing atom a.
func (st *Strings) AtomStr(a Atom) StrID {
	if int(a) >= len(st.AtomStrs) {
		return 0
	}
	return st.AtomStrs[a]
}

// ByteLen returns the byte length of string buffer id.
func (st *Strings) ByteLen(id StrID) int {
	return len(st.Get(id))
}

// AppendsInPlace reports whether buffer id can be extended in place.
func (st *Strings) AppendsInPlace(id StrID) bool {
	return int(id) < len(st.Bufs) && st.Bufs[id].Builder
}

// AtLimit reports whether live string slots have reached limit.
func (st *Strings) AtLimit(limit int) bool {
	return len(st.Bufs)-st.Freed >= limit
}

// Concat concatenates the given string parts into a new string buffer.
func (st *Strings) Concat(parts []StrID) StrID {
	// Handle trivial empty and single-part concatenations without building.
	if len(parts) == 0 {
		return st.Alloc("")
	}
	if len(parts) == 1 {
		return parts[0]
	}

	// Pre-size the builder to avoid intermediate reallocations.
	var b strings.Builder
	total := 0
	for _, p := range parts {
		total += len(st.Get(p))
	}
	b.Grow(total)

	// Append all string fragments and store the result as a builder entry.
	for _, p := range parts {
		b.WriteString(st.Get(p))
	}
	sid := StrID(len(st.Bufs))
	st.Bufs = append(st.Bufs, StrEntry{Text: b.String(), Builder: true})
	return sid
}

// FromUTF16Units converts UTF-16 code units into a Go string.
func FromUTF16Units(units []uint16) string {
	return string(utf16.Decode(units))
}

// PropFlags describes property descriptor attributes.
type PropFlags uint8

const (
	PropWritable     PropFlags = 1 << 0
	PropEnumerable   PropFlags = 1 << 1
	PropConfigurable PropFlags = 1 << 2
	PropDefault      PropFlags = PropWritable | PropEnumerable | PropConfigurable
	PropHidden       PropFlags = PropWritable | PropConfigurable
)

// Prop stores an object's named own property.
type Prop struct {
	Key    Atom
	Value  Value
	Flags  PropFlags
	Getter *Value
	Setter *Value
}

// PropTable stores own properties on an object with an optional index for fast lookup.
type PropTable struct {
	List  []Prop
	index map[Atom]int
}

// Get looks up a property by Atom key.
func (pt *PropTable) Get(key Atom) (*Prop, bool) {
	if pt.index != nil {
		if idx, ok := pt.index[key]; ok {
			return &pt.List[idx], true
		}
		return nil, false
	}
	for i := range pt.List {
		if pt.List[i].Key == key {
			return &pt.List[i], true
		}
	}
	return nil, false
}

// Set updates an existing property or inserts a new one with the given flags.
func (pt *PropTable) Set(key Atom, val Value, flags PropFlags) {
	if p, ok := pt.Get(key); ok {
		p.Value = val
		return
	}
	pt.PushNew(key, val, flags)
}

// PushNew appends a new property without checking for duplicates.
func (pt *PropTable) PushNew(key Atom, val Value, flags PropFlags) {
	idx := len(pt.List)
	pt.List = append(pt.List, Prop{Key: key, Value: val, Flags: flags})
	if pt.index != nil {
		pt.index[key] = idx
	} else if len(pt.List) > 8 {
		pt.index = make(map[Atom]int, len(pt.List))
		for i, p := range pt.List {
			pt.index[p.Key] = i
		}
	}
}

// Delete removes a property by key if configurable, returning whether deletion succeeded.
func (pt *PropTable) Delete(key Atom) bool {
	// Locate the property index via the hash index or linear scan.
	idx := -1
	if pt.index != nil {
		var ok bool
		idx, ok = pt.index[key]
		if !ok {
			return true
		}
	} else {
		for i := range pt.List {
			if pt.List[i].Key == key {
				idx = i
				break
			}
		}
		if idx < 0 {
			return true
		}
	}
	if pt.List[idx].Flags&PropConfigurable == 0 {
		return false
	}
	pt.List = append(pt.List[:idx], pt.List[idx+1:]...)
	if pt.index != nil {
		delete(pt.index, key)
		for i := idx; i < len(pt.List); i++ {
			pt.index[pt.List[i].Key] = i
		}
	}
	return true
}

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
)

// ObjPlain is an alias of ObjOrdinary used by host code for plain objects.
const ObjPlain = ObjOrdinary

// Failure stores diagnostic metadata attached to an error object.
type Failure struct {
	Kind    DiagnosticKind
	Message string
	Offset  *uint32
	Source  uint32
	Host    bool
	Trace   string
}

// ClosureData holds the function prototype and captured cell indices of a closure.
type ClosureData struct {
	Proto  *FuncProto
	Upvals []uint32
	Home   Id
}

// NativeData holds a native function pointer and optional bound data value.
type NativeData struct {
	Fn   NativeFn
	Data Value
	Name string
}

// BoundData holds the target callable, bound receiver, and prepended arguments.
type BoundData struct {
	Target Value
	This   Value
	Args   []Value
}

// GenStatus represents the lifecycle state of a generator.
type GenStatus uint8

const (
	GenSuspended GenStatus = iota
	GenRunning
	GenDone
)

// GenState holds the execution state of a synchronous generator.
type GenState struct {
	Status GenStatus
	Saved  *SavedFrame
}

// AsyncGenRequest represents a queued next/throw/return request on an async generator.
type AsyncGenRequest struct {
	Kind    uint8
	Value   Value
	Promise Id
}

// AsyncGenState holds the execution state and request queue of an async generator.
type AsyncGenState struct {
	State GenState
	Queue []AsyncGenRequest
}

// PromiseStatus represents whether a promise is pending, fulfilled, or rejected.
type PromiseStatus uint8

const (
	PromisePending PromiseStatus = iota
	PromiseFulfilled
	PromiseRejected
)

// PromiseData holds a promise's settlement state and registered reactions.
type PromiseData struct {
	Status    PromiseStatus
	Value     Value
	Reactions []Reaction
	Handled   bool
}

// NsPath identifies a host namespace path.
type NsPath struct {
	Name   Atom
	Parent Id
	Root   bool
}

// NsRef describes a resolved namespace reference.
type NsRef struct {
	Name Atom
	Path []Atom
}

// Thrown records the source location where an exception was originally thrown.
type Thrown struct {
	Source uint32
	Offset uint32
	Stack  string
}

// Obj represents a heap-allocated object in the VM.
type Obj struct {
	Proto     Id
	Shape     uint32
	Kind      ObjKind
	Contained bool
	Props     PropTable

	// Kind-specific payloads.
	Items    []Value
	Closure  *ClosureData
	Native   *NativeData
	Bound    *BoundData
	Failure  *Failure
	Gen      *GenState
	AsyncGen *AsyncGenState
	Promise  *PromiseData
	BigInt   *big.Int
	Ns       *NsPath

	// Flags holds host-level object flags such as FlagOpaque.
	Flags ObjFlags

	// Host built-in payloads (see api.go).
	Table   *OrderedMap     // ObjMap, ObjSet
	MapIter *MapIterData    // ObjMapIter
	HostGen *GeneratorData  // ObjGenerator driven by a host step function
	Storage []byte          // ObjStorage
	Bytes   *BytesView      // ObjBytes
	Decoder *DecoderData    // ObjDecoder
	Exotic  *ExoticIterData // ObjExoticIter
	// Data holds a payload owned by a host built-in package, such as the
	// state of an ObjIterHelper.
	Data any
}

// NewObj constructs an Obj with the given prototype and kind.
func NewObj(proto Id, kind ObjKind) Obj {
	return Obj{Proto: proto, Kind: kind}
}

// Heap stores all allocated objects indexed by Id.
type Heap struct {
	Objs  []Obj
	Shape uint32
}

// Len returns the number of object slots in the heap.
func (h *Heap) Len() int { return len(h.Objs) }

// Push appends obj to the heap and returns its Id.
func (h *Heap) Push(obj Obj) Id {
	id := Id(len(h.Objs))
	h.Objs = append(h.Objs, obj)
	return id
}

// Get returns a pointer to the object at id.
func (h *Heap) Get(id Id) *Obj {
	return &h.Objs[id]
}

// Settlement represents the outcome of an asynchronous host task.
type Settlement struct {
	Value       Value
	Err         Value
	IsErr       bool
	Interrupted bool
}

// Meter tracks fuel, handover fuel, and step counts for a VM run.
type Meter struct {
	Fuel     int32
	Handover int32
	Steps    uint64
	Counted  bool
	Bytecode bool
}

// HostTask represents a settled host promise ready to be delivered to the VM inbox.
type HostTask struct {
	Promise    Id
	Settlement Settlement
}

// RunHost holds host integration state: metering, queued async calls, and settled tasks.
type RunHost struct {
	Meter       Meter
	SuspendReq  bool
	Queued      []Id
	WaitingCnt  int
	ReadyTasks  []HostTask
	Suggestions map[Id][]string
	OnSettle    func(v *Vm, promise Id, s Settlement)
	OnLaunch    func(v *Vm)
	OnNamespace func(v *Vm, id Id, args []Value, callee Value) Res
}

// HasReady reports whether any settled host tasks are ready to be polled.
func (h *RunHost) HasReady() bool {
	return len(h.ReadyTasks) > 0
}

// PollReady drains and returns all ready host tasks.
func (h *RunHost) PollReady() []HostTask {
	out := h.ReadyTasks
	h.ReadyTasks = nil
	return out
}

// Waiting reports whether the host has outstanding asynchronous operations.
func (h *RunHost) Waiting() bool {
	return h.WaitingCnt > 0
}

// HeapMeter tracks approximate heap allocation debt against Limits.MaxHeapBytes.
type HeapMeter struct {
	Debt  uint64
	Limit uint64
}

// SliceState tracks continuous execution time without awaiting for Limits.SliceMS.
type SliceState struct {
	Start   time.Time
	Elapsed time.Duration
	Paused  bool
}
