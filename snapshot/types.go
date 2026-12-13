package snapshot

import (
	"fmt"
	"math"
	"sync"
	"time"
)

// PackageVersion is the build version embedded in snapshot build identifiers.
const PackageVersion = "0.1.0"

// MaxValueDepthLimit bounds the maximum nesting depth accepted for host values.
const MaxValueDepthLimit = 1024

// SymLast is the highest reserved symbol atom identifier.
// Atom identifiers greater than SymLast represent string property keys.
const SymLast Atom = 64

// ID identifies an object in a VM heap.
type ID uint32

// Atom identifies an interned string or symbol in a VM string table.
type Atom uint32

// StrID identifies a string buffer in a VM string table.
type StrID uint32

// ValueKind discriminates the runtime representation of a JS Value.
type ValueKind uint8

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

// Value represents a tagged runtime value in the VM.
type Value struct {
	Kind ValueKind
	Bool bool
	Num  float64
	U32  uint32
}

// UndefValue returns the undefined Value.
func UndefValue() Value { return Value{Kind: ValUndef} }

// NullValue returns the null Value.
func NullValue() Value { return Value{Kind: ValNull} }

// BoolValue returns a boolean Value.
func BoolValue(b bool) Value { return Value{Kind: ValBool, Bool: b} }

// NumValue returns a numeric Value.
func NumValue(n float64) Value { return Value{Kind: ValNum, Num: n} }

// StrValue returns a string-reference Value.
func StrValue(id StrID) Value { return Value{Kind: ValStr, U32: uint32(id)} }

// ObjValue returns an object-reference Value.
func ObjValue(id ID) Value { return Value{Kind: ValObj, U32: uint32(id)} }

// SymValue returns a symbol Value.
func SymValue(id Atom) Value { return Value{Kind: ValSym, U32: uint32(id)} }

// BigValue returns a BigInt-reference Value.
func BigValue(id uint32) Value { return Value{Kind: ValBig, U32: id} }

// UninitValue returns the uninitialized TDZ sentinel Value.
func UninitValue() Value { return Value{Kind: ValUninit} }

// Equal reports whether two Values are bitwise equal (treating NaNs as equal).
func (v Value) Equal(other Value) bool {
	if v.Kind != other.Kind {
		return false
	}
	switch v.Kind {
	case ValBool:
		return v.Bool == other.Bool
	case ValNum:
		if math.IsNaN(v.Num) && math.IsNaN(other.Num) {
			return true
		}
		return math.Float64bits(v.Num) == math.Float64bits(other.Num)
	case ValStr, ValObj, ValSym, ValBig:
		return v.U32 == other.U32
	default:
		return true
	}
}

// Slot holds a mutable VM value cell (e.g. upvalue cell or stack entry).
type Slot struct {
	Val Value
}

// Get returns the value stored in the slot.
func (s Slot) Get() Value { return s.Val }

// Set updates the value stored in the slot.
func (s *Slot) Set(v Value) { s.Val = v }

// PropSlot represents an own property descriptor on an object.
type PropSlot struct {
	Value        Value
	Getter       Value
	HasGetter    bool
	Enumerable   bool
	Writable     bool
	Configurable bool
}

// SavedStr represents a serialized string table entry.
type SavedStr struct {
	Text    string
	Builder bool
	Builtin bool
}

// Strings is the VM string and atom interner table.
type Strings struct {
	Bufs      []SavedStr
	Atoms     []string
	AtomIndex map[string]Atom
	GC        GCState
}

// NewStrings creates an empty Strings table.
func NewStrings() *Strings {
	return &Strings{
		AtomIndex: make(map[string]Atom),
	}
}

// FreshStrings creates a Strings table initialized with built-in symbol slots.
func FreshStrings() *Strings {
	return &Strings{
		Bufs:      make([]SavedStr, 0, 16),
		Atoms:     make([]string, 0, 16),
		AtomIndex: make(map[string]Atom, 16),
	}
}

// Clone returns a deep copy of the Strings table.
func (s *Strings) Clone() *Strings {
	// Handle nil receiver by returning an empty table.
	if s == nil {
		return NewStrings()
	}
	cp := &Strings{
		Bufs:      append([]SavedStr(nil), s.Bufs...),
		Atoms:     append([]string(nil), s.Atoms...),
		AtomIndex: make(map[string]Atom, len(s.AtomIndex)),
		GC:        s.GC.Clone(),
	}
	for k, v := range s.AtomIndex {
		cp.AtomIndex[k] = v
	}
	return cp
}

// Intern returns the Atom for name, creating one if it does not yet exist.
func (s *Strings) Intern(name string) Atom {
	// Return existing atom if already interned, otherwise assign the next ID.
	if a, ok := s.AtomIndex[name]; ok {
		return a
	}
	a := SymLast + 1 + Atom(len(s.Atoms))
	s.Atoms = append(s.Atoms, name)
	s.AtomIndex[name] = a
	return a
}

// Lookup returns the Atom for name if interned.
func (s *Strings) Lookup(name string) (Atom, bool) {
	a, ok := s.AtomIndex[name]
	return a, ok
}

// AddString appends a string buffer and returns its StrID.
func (s *Strings) AddString(text string, builder, builtin bool) StrID {
	id := StrID(len(s.Bufs))
	s.Bufs = append(s.Bufs, SavedStr{Text: text, Builder: builder, Builtin: builtin})
	return id
}

// Counts returns the current (bufs, atoms) lengths.
func (s *Strings) Counts() (int, int) {
	if s == nil {
		return 0, 0
	}
	return len(s.Bufs), len(s.Atoms)
}

// SaveFrom returns string buffers and atom names added after base counts.
func (s *Strings) SaveFrom(baseBufs, baseAtoms int) ([]SavedStr, []string) {
	// Slice out buffers and atoms appended after the base snapshot boundary.
	var texts []SavedStr
	if baseBufs < len(s.Bufs) {
		texts = append([]SavedStr(nil), s.Bufs[baseBufs:]...)
	}
	var atoms []string
	if baseAtoms < len(s.Atoms) {
		atoms = append([]string(nil), s.Atoms[baseAtoms:]...)
	}
	return texts, atoms
}

// RestoreFrom appends saved string buffers and atom names onto the table.
func (s *Strings) RestoreFrom(baseBufs, baseAtoms int, texts []SavedStr, atoms []string) {
	if baseBufs <= len(s.Bufs) {
		s.Bufs = append(s.Bufs[:baseBufs], texts...)
	} else {
		s.Bufs = append(s.Bufs, texts...)
	}
	if baseAtoms <= len(s.Atoms) {
		s.Atoms = s.Atoms[:baseAtoms]
	}
	s.AtomIndex = make(map[string]Atom, len(s.Atoms)+len(atoms))
	for i, name := range s.Atoms {
		s.AtomIndex[name] = SymLast + 1 + Atom(i)
	}
	for _, name := range atoms {
		s.Intern(name)
	}
}

// DiagnosticKind classifies runtime or compilation diagnostics.
type DiagnosticKind string

const (
	DiagnosticSyntaxError      DiagnosticKind = "SyntaxError"
	DiagnosticTypeError        DiagnosticKind = "TypeError"
	DiagnosticReferenceError   DiagnosticKind = "ReferenceError"
	DiagnosticRangeError       DiagnosticKind = "RangeError"
	DiagnosticExecutionFailure DiagnosticKind = "ExecutionFailure"
)

// Diagnostic reports a structured compilation or runtime error.
type Diagnostic struct {
	Kind        DiagnosticKind
	Message     string
	Location    string
	Suggestions []string
}

func (d *Diagnostic) Error() string {
	return fmt.Sprintf("%s: %s", d.Kind, d.Message)
}

// Clock selects the time source for execution limits.
type Clock uint8

const (
	ClockWall Clock = iota
	ClockThreadCPU
)

// Limits configures execution bounds for a VM run.
type Limits struct {
	TimeoutMS      *uint64
	MaxOutputBytes *uint64
	MaxHeapBytes   *uint64
	SliceMS        *uint64
	Clock          Clock
	MaxValueDepth  *uint64
	MaxSourceBytes *uint64
	MaxSteps       *uint64
}

// Carried tracks accumulated CPU and slice durations across suspend/resume.
type Carried struct {
	Stretch      time.Duration
	StretchTotal time.Duration
	Total        time.Duration
	Waited       time.Duration
}

// OpKind identifies a bytecode instruction opcode.
type OpKind uint8

const (
	OpNop OpKind = iota
	OpLoadConst
	OpGetProp
	OpSetProp
	OpGetMethod
	OpGetPropLocal
	OpCall
	OpReturn
	OpThrow
)

// Op represents a single bytecode instruction.
// GetProp, SetProp, GetMethod, and GetPropLocal carry an ephemeral IC slot in IC
// (or upper 16 bits of A for GetPropLocal) that is omitted from logical bytecode hashes.
type Op struct {
	Kind OpKind
	A    uint32
	IC   uint32
}

// ProtoMeta holds immutable debug/source metadata shared across compiled prototypes.
type ProtoMeta struct {
	Name   string
	Pos    []uint32
	Source string
}

// FuncProto holds bytecode and metadata for a compiled function.
type FuncProto struct {
	Code    []Op
	IC      []uint64
	NLocals uint32
	Meta    *ProtoMeta
}

// Program represents a compiled JS/TS program.
type Program struct {
	Protos []*FuncProto
	Consts []Value
}

// ModuleSource records the source text of a loaded module.
type ModuleSource struct {
	Name       string
	Code       string
	TypeScript bool
	LineOffset uint32
}

// LoadedCodeState tracks dynamically loaded modules in a VM.
type LoadedCodeState struct {
	Sources []*ModuleSource
	Loads   []uint32
}

// CompiledModule represents a precompiled JS/TS module for boot extensions.
type CompiledModule struct {
	Name       string
	Code       string
	TypeScript bool
	Program    *Program
	// Execute optionally provides custom synchronous execution behavior when running in a VM.
	Execute func(vm *VM) (Value, error)
}

// TemplateSite holds cooked and raw strings for a tagged template literal.
type TemplateSite struct {
	Cooked []string
	Raw    []string
}

// CallSite records a source offset and optional loaded module index.
type CallSite struct {
	Offset uint32
	Source uint32
}

// IsProgram reports whether the call site refers to the main program (source 0).
func (c CallSite) IsProgram() bool { return c.Source == 0 }

// Thrown records where a promise rejection was thrown.
type Thrown struct {
	Offset uint32
	Trace  string
	Source uint32
}

// OrderedEntry is a single key-value entry in an OrderedMap.
type OrderedEntry struct {
	Key Value
	Val Value
}

// OrderedMap preserves insertion order for JS Map/Set/WeakMap/WeakSet objects.
type OrderedMap struct {
	Entries []OrderedEntry
	Weak    bool
}

// ObjKind discriminates the internal payload of a heap object.
type ObjKind uint8

const (
	KindPlain ObjKind = iota
	KindArray
	KindClosure
	KindNative
	KindMap
	KindSet
	KindWeakMap
	KindWeakSet
	KindRegExp
	KindDate
	KindURL
	KindHeaders
	KindTypedArray
	KindArrayBuffer
	KindError
	KindBound
	KindPromise
	KindGenerator
	KindNamespace
	KindHostFn
	KindBigIntObj
)

// NativeFn is a built-in VM native function identified by name.
type NativeFn struct {
	Name string
}

// Closure holds a function prototype and captured upvalues.
type Closure struct {
	Proto  *FuncProto
	Upvals []uint32
	This   Value
	Home   Value
	Fields Value
}

// BoundFunc holds target, receiver, and bound arguments for Function.prototype.bind.
type BoundFunc struct {
	Target Value
	This   Value
	Args   []Value
}

// RegExpData holds a JS RegExp's source pattern and flags.
type RegExpData struct {
	Source string
	Flags  string
}

// PromiseState identifies the state of a JS Promise.
type PromiseState uint8

const (
	PromisePending PromiseState = iota
	PromiseFulfilled
	PromiseRejected
)

// Reaction is a promise fulfillment/rejection handler.
type Reaction struct {
	Promise ID
	Handler Value
	Kind    uint8
}

// PromiseData holds the internal state of a JS Promise.
type PromiseData struct {
	State     PromiseState
	Result    Value
	Reactions []Reaction
	Thrown    *Thrown
}

// GenState holds a generator's suspended frame state.
type GenState struct {
	Frame *SavedFrame
	Done  bool
}

// Obj represents a heap-allocated JS object.
type Obj struct {
	Proto     *ID
	Kind      ObjKind
	Props     map[Atom]PropSlot
	PropOrder []Atom

	// Kind-specific payloads (only the field matching Kind is populated).
	Array       []Value
	Closure     *Closure
	NativeName  string
	Map         *OrderedMap
	RegExp      *RegExpData
	DateMS      float64
	URLHref     string
	Headers     [][2]string
	TypedArr    *TypedArray
	ArrayBuf    []byte
	ErrorName   string
	ErrorMsg    string
	Bound       *BoundFunc
	Promise     *PromiseData
	Generator   *GenState
	NamespaceID string
	HostFnIdx   uint32
	BigIntHex   string
}

// NewObj constructs an Obj with an optional prototype and kind.
func NewObj(proto *ID, kind ObjKind) Obj {
	return Obj{
		Proto: proto,
		Kind:  kind,
		Props: make(map[Atom]PropSlot),
	}
}

// SetProp sets an own property on the object, maintaining insertion order.
func (o *Obj) SetProp(key Atom, slot PropSlot) {
	if o.Props == nil {
		o.Props = make(map[Atom]PropSlot)
	}
	if _, exists := o.Props[key]; !exists {
		o.PropOrder = append(o.PropOrder, key)
	}
	o.Props[key] = slot
}

// Clone returns a deep copy of Obj suitable for cloning a BootImage into a fresh VM.
func (o Obj) Clone() Obj {
	// Copy prototype reference and own property storage.
	cp := o
	if o.Proto != nil {
		p := *o.Proto
		cp.Proto = &p
	}
	if o.Props != nil {
		cp.Props = make(map[Atom]PropSlot, len(o.Props))
		for k, v := range o.Props {
			cp.Props[k] = v
		}
	}
	if o.PropOrder != nil {
		cp.PropOrder = append([]Atom(nil), o.PropOrder...)
	}

	// Copy collection and buffer payloads.
	if o.Array != nil {
		cp.Array = append([]Value(nil), o.Array...)
	}
	if o.Closure != nil {
		cl := *o.Closure
		cl.Upvals = append([]uint32(nil), o.Closure.Upvals...)
		cp.Closure = &cl
	}
	if o.Map != nil {
		cp.Map = &OrderedMap{
			Entries: append([]OrderedEntry(nil), o.Map.Entries...),
			Weak:    o.Map.Weak,
		}
	}
	if o.RegExp != nil {
		re := *o.RegExp
		cp.RegExp = &re
	}
	if o.Headers != nil {
		cp.Headers = append([][2]string(nil), o.Headers...)
	}
	if o.ArrayBuf != nil {
		cp.ArrayBuf = append([]byte(nil), o.ArrayBuf...)
	}

	// Copy typed-array, bound-function, promise, and generator payloads.
	if o.TypedArr != nil {
		ta := *o.TypedArr
		cp.TypedArr = &ta
	}
	if o.Bound != nil {
		b := *o.Bound
		b.Args = append([]Value(nil), o.Bound.Args...)
		cp.Bound = &b
	}
	if o.Promise != nil {
		pr := *o.Promise
		pr.Reactions = append([]Reaction(nil), o.Promise.Reactions...)
		if o.Promise.Thrown != nil {
			th := *o.Promise.Thrown
			pr.Thrown = &th
		}
		cp.Promise = &pr
	}
	if o.Generator != nil {
		g := *o.Generator
		cp.Generator = &g
	}
	return cp
}

// Heap manages VM objects and slab chunks.
type Heap struct {
	Objs      []Obj
	ChunkSize int
	Weak      bool
	Marks     []uint64
}

// DefaultHeapChunkSize is the default slab size for heap allocations.
const DefaultHeapChunkSize = 64

// NewHeap constructs a Heap with default chunk sizing.
func NewHeap() Heap {
	return Heap{
		Objs:      make([]Obj, 0, DefaultHeapChunkSize),
		ChunkSize: DefaultHeapChunkSize,
	}
}

// FromBootHeap clones a BootImage's flattened object slice into an independent Heap.
func FromBootHeap(objs []Obj, weak bool) Heap {
	cloned := make([]Obj, len(objs))
	for i, o := range objs {
		cloned[i] = o.Clone()
	}
	return Heap{
		Objs:      cloned,
		ChunkSize: DefaultHeapChunkSize,
		Weak:      weak,
	}
}

// Len returns the number of allocated objects in the heap.
func (h *Heap) Len() int { return len(h.Objs) }

// Alloc appends an object to the heap and returns its ID.
func (h *Heap) Alloc(o Obj) ID {
	id := ID(len(h.Objs))
	if o.Kind == KindWeakMap || o.Kind == KindWeakSet {
		h.Weak = true
	}
	h.Objs = append(h.Objs, o)
	return id
}

// FlattenForBoot returns a dense copy of heap objects suitable for caching in a BootImage.
func (h *Heap) FlattenForBoot() ([]Obj, error) {
	out := make([]Obj, len(h.Objs))
	for i, o := range h.Objs {
		out[i] = o.Clone()
	}
	return out, nil
}

// ShrinkToFit releases excess capacity after garbage collection.
func (h *Heap) ShrinkToFit() {
	if cap(h.Objs) > len(h.Objs) {
		trimmed := make([]Obj, len(h.Objs))
		copy(trimmed, h.Objs)
		h.Objs = trimmed
	}
	h.Marks = nil
}

// GCState tracks garbage collector limits and mark/free tables.
type GCState struct {
	ObjLimit  uint64
	CellLimit uint64
	MarkStack []uint32
	FreeList  []uint32
}

// Clone copies the GCState.
func (g GCState) Clone() GCState {
	return GCState{
		ObjLimit:  g.ObjLimit,
		CellLimit: g.CellLimit,
		MarkStack: append([]uint32(nil), g.MarkStack...),
		FreeList:  append([]uint32(nil), g.FreeList...),
	}
}

// StdBuiltins tracks lazy standard built-in initialization flags.
type StdBuiltins struct {
	RegExp         bool
	Date           bool
	Uint8          bool
	Buffer         bool
	TextEncoder    bool
	TextDecoder    bool
	WeakMap        bool
	WeakSet        bool
	IteratorHelper bool
	URIError       bool
	URL            bool
	Params         bool
	Headers        bool
	Loaded         bool
	ArrayBuffer    bool
	Typed          bool
	BigInt         bool
	DataView       bool
	Crypto         bool
}

// Realm holds the core intrinsic prototype object IDs for a VM.
type Realm struct {
	ObjectProto   ID
	FunctionProto ID
	ArrayProto    ID
	Std           StdBuiltins
}

// Names caches frequently used interned Atoms in a VM.
type Names struct {
	Length  Atom
	Message Atom
	Name    Atom
}

// Frame represents an active call frame on the VM call stack.
type Frame struct {
	Func   *FuncProto
	PC     uint32
	Base   uint32
	Upvals []uint32
	This   Value
	Site   *CallSite
}

// SavedFrame represents a suspended generator or coroutine frame.
type SavedFrame struct {
	Frame *Frame
	Stack []Value
}

// Coroutine represents a suspended async/generator coroutine.
type Coroutine struct {
	ID    uint32
	Saved *SavedFrame
}

// Handler represents an active exception handler in the VM.
type Handler struct {
	FrameIdx uint32
	CatchPC  uint32
	StackTop uint32
}

// Job represents a queued microtask job.
type Job struct {
	Callee Value
	This   Value
	Args   []Value
}

// ConsoleState holds console counters, timers, and indentation.
type ConsoleState struct {
	Counts map[string]uint32
	Timers map[string]float64
	Indent uint32
}

// SessionState holds optional session-level exports.
type SessionState struct {
	Exports *Value
}

// BigIntIntern holds interned BigInt values as canonical hex strings.
type BigIntIntern struct {
	Values []string
}

// Clone returns a copy of BigIntIntern.
func (b BigIntIntern) Clone() BigIntIntern {
	return BigIntIntern{Values: append([]string(nil), b.Values...)}
}

// VM is the execution state of a IsoJS virtual machine.
type VM struct {
	Host           *RunHost
	Limits         Limits
	Atoms          *Strings
	Heap           Heap
	GC             GCState
	Cells          []Slot
	Stack          []Slot
	Frames         []*Frame
	SpareFrames    []*Frame
	Handlers       []Handler
	Realm          Realm
	Names          Names
	GlobalMap      map[Atom]Value
	Globals        []Value
	GlobalNames    []Atom
	CharStrs       []StrID
	Protos         []*FuncProto
	NativeProto    *FuncProto
	Consts         []Value
	Templates      []TemplateSite
	TemplateObjs   []*ID
	Jobs           []Job
	Inbox          []InboxEntry
	Coroutines     []Coroutine
	FreeCoroutines []uint32
	Logs           []string
	Console        *ConsoleState
	RNG            uint64
	ArraysWalked   bool
	LazyBuiltins   []uint32
	LoadedCode     *LoadedCodeState
	BigInts        BigIntIntern
	Session        *SessionState
	SnapshotBase   Base
	LineOffset     uint32
	StepsUsed      uint64
	Code           string
	Fatal          *Diagnostic
	NoUpvals       []uint32
	NativeList     []NativeFn
	mu             sync.Mutex
}

// InboxEntry pairs a target promise ID with a host settlement.
type InboxEntry struct {
	Promise    ID
	Settlement Settlement
}

// NewVM initializes a fresh VM with built-in prototypes and default state.
func NewVM(host *RunHost, limits Limits, atoms *Strings) *VM {
	if host == nil {
		host = BareRunHost()
	}
	if atoms == nil {
		atoms = FreshStrings()
	}
	vm := &VM{
		Host:        host,
		Limits:      limits,
		Atoms:       atoms,
		Heap:        NewHeap(),
		GlobalMap:   make(map[Atom]Value),
		NativeProto: &FuncProto{Meta: &ProtoMeta{Name: "<native>"}},
		RNG:         1,
	}
	vm.Setup()
	return vm
}

// Setup installs the core realm intrinsics (Object.prototype, Function.prototype, Array.prototype)
// and standard built-in native functions in deterministic order.
func (vm *VM) Setup() {
	if vm.Heap.Len() > 0 {
		return
	}
	objProto := vm.Heap.Alloc(NewObj(nil, KindPlain))
	fnProto := vm.Heap.Alloc(NewObj(&objProto, KindPlain))
	arrProto := vm.Heap.Alloc(NewObj(&objProto, KindPlain))
	vm.Realm = Realm{
		ObjectProto:   objProto,
		FunctionProto: fnProto,
		ArrayProto:    arrProto,
	}
	vm.Names = Names{
		Length:  vm.Atoms.Intern("length"),
		Message: vm.Atoms.Intern("message"),
		Name:    vm.Atoms.Intern("name"),
	}
	vm.NativeList = defaultNatives()
	for _, n := range vm.NativeList {
		o := NewObj(&fnProto, KindNative)
		o.NativeName = n.Name
		vm.Heap.Alloc(o)
	}
	vm.SnapshotBase = BaseOf(vm)
}

func defaultNatives() []NativeFn {
	return []NativeFn{
		{Name: "Object.keys"},
		{Name: "Object.values"},
		{Name: "Array.isArray"},
		{Name: "Boolean.prototype.toString"},
		{Name: "Boolean.prototype.valueOf"},
		{Name: "Number.isNaN"},
		{Name: "JSON.parse"},
		{Name: "JSON.stringify"},
	}
}
