package sessions

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"unsafe"
)

// VM and object flag constants.
const (
	// MaxArrayLen is the maximum length of a JavaScript array (2^32 - 1).
	MaxArrayLen = (1 << 32) - 1

	// RunStackBudget is the default native stack budget in bytes for a run.
	RunStackBudget = 1 << 20

	// SymLast is the highest atom ID reserved for well-known symbols.
	SymLast Atom = 16

	// LazyBytes marks that typed array / ArrayBuffer builtins have been initialized.
	LazyBytes uint32 = 1 << 0
)

// Approximate byte costs used by the max_heap_bytes accounting model and
// AllocatedBytes, plus the allocation debt that triggers incremental GC.
const (
	// objHeaderBytes is the fixed per-object cost charged for every heap object.
	objHeaderBytes = 64
	// propSlotBytes is the cost charged per own property slot.
	propSlotBytes = 32
	// elemSlotBytes is the cost charged per dense array element slot.
	elemSlotBytes = 16
	// atomBufEntryBytes is the per-entry cost of the atom table buffers.
	atomBufEntryBytes = 24
	// globalMapEntryBytes is the per-entry cost of the global name map.
	globalMapEntryBytes = 32
	// globalSlotBytes is the per-slot cost of the indexed globals table.
	globalSlotBytes = 16
	// gcDebtThreshold is the allocation debt (or per-call allocation count)
	// at which a bounded incremental GC step is started.
	gcDebtThreshold = 512
)

// Object flags.
const (
	FlagFrozen        uint16 = 1 << 0
	FlagSealed        uint16 = 1 << 1
	FlagNonExtensible uint16 = 1 << 2
	FlagSparse        uint16 = 1 << 3
	FlagNamespace     uint16 = 1 << 4
)

// Property descriptor flags.
const (
	PropEnumerable   uint8 = 1 << 0
	PropWritable     uint8 = 1 << 1
	PropConfigurable uint8 = 1 << 2
	PropAccessor     uint8 = 1 << 3
	PropPendingStack uint8 = 1 << 4
)

// ObjID identifies a slot in the VM object heap.
type ObjID uint32

// Atom identifies an interned property key or string.
type Atom uint32

// StrID identifies a string in the VM string table.
type StrID uint32

// BigID identifies a BigInt in the VM bigint table.
type BigID uint32

// DiagnosticKind classifies a fatal or compilation diagnostic.
type DiagnosticKind int

const (
	DiagnosticParseError DiagnosticKind = iota
	DiagnosticExecutionFailure
	DiagnosticTimeout
	DiagnosticMemoryLimit
	DiagnosticInterrupted
	DiagnosticRuntimeError
)

// Diagnostic describes an execution or compilation failure.
type Diagnostic struct {
	Kind    DiagnosticKind
	Message string
}

// Error implements the error interface by returning the diagnostic message.
func (d *Diagnostic) Error() string {
	return d.Message
}

// Refusal classifies why a session or run cannot be suspended or snapshotted.
type Refusal int

const (
	RefusalNone Refusal = iota
	RefusalHostCallInFlight
	RefusalSuspendGuard
	RefusalStreamingResponse
	RefusalSessionFailed
	RefusalNotSnapshotable
)

// SuspendError is returned when saving a session snapshot is refused.
type SuspendError struct {
	Refusal Refusal
	Message string
}

// Error implements the error interface by returning the refusal message.
func (e *SuspendError) Error() string {
	return e.Message
}

// SnapshotError is returned when restoring a session snapshot fails.
type SnapshotError struct {
	Message string
}

// Error implements the error interface by returning the restore failure message.
func (e *SnapshotError) Error() string {
	return e.Message
}

// Snapshot captures a durable session's state for later restoration.
type Snapshot struct {
	buildID      string
	bytecodeHash uint64
	exports      Value
	globals      map[string]Value
	modules      []*CompiledModule
}

// BuildID returns the engine build identifier that created this snapshot.
func (s *Snapshot) BuildID() string {
	if s == nil {
		return ""
	}
	return s.buildID
}

// BytecodeHash returns the hash of the bytecode captured in this snapshot.
func (s *Snapshot) BytecodeHash() uint64 {
	if s == nil {
		return 0
	}
	return s.bytecodeHash
}

// Capture builds a snapshot from a VM's current durable state.
func Capture(vm *VM, buildID string, bytecodeHash uint64) (*Snapshot, error) {
	// Reject snapshotting when the VM is inactive, fatal, live, or has in-flight host state.
	if vm == nil {
		return nil, &SuspendError{Refusal: RefusalSessionFailed, Message: "session has no active VM"}
	}
	if vm.Fatal != nil {
		return nil, &SuspendError{Refusal: RefusalSessionFailed, Message: vm.Fatal.Message}
	}
	if vm.Live != nil {
		return nil, &SuspendError{Refusal: RefusalNotSnapshotable, Message: "live sessions cannot be snapshotted"}
	}
	if vm.Host.SyncDepth > 0 {
		return nil, &SuspendError{Refusal: RefusalHostCallInFlight, Message: "cannot save while host call is in flight"}
	}
	if vm.Host.SuspendGuards > 0 {
		return nil, &SuspendError{Refusal: RefusalSuspendGuard, Message: "cannot save while suspend guard is active"}
	}
	if vm.Host.StreamingResponses > 0 {
		return nil, &SuspendError{Refusal: RefusalStreamingResponse, Message: "cannot save while streaming response is live"}
	}

	// Copy durable exports, globals, and loaded module list into the snapshot.
	exports := ValueUndef()
	if vm.Session != nil && vm.Session.Exports != nil {
		exports = *vm.Session.Exports
	}
	globalsCopy := make(map[string]Value, len(vm.GlobalMap))
	for k, v := range vm.GlobalMap {
		globalsCopy[vm.Atoms.Text(k)] = v
	}
	modsCopy := append([]*CompiledModule(nil), vm.LoadedModules...)
	return &Snapshot{
		buildID:      buildID,
		bytecodeHash: bytecodeHash,
		exports:      exports,
		globals:      globalsCopy,
		modules:      modsCopy,
	}, nil
}

// Clock selects how timeouts are measured.
type Clock int

const (
	ClockWall Clock = iota
	ClockThreadCPU
)

// Limits configures per-run and per-entry execution budgets.
type Limits struct {
	TimeoutMs      *uint64
	SliceMs        *uint64
	MaxHeapBytes   *uint64
	MaxSourceBytes *int
	MaxSteps       *uint64
	Clock          Clock
}

// Validate checks that the configured limits are internally consistent.
func (l Limits) Validate() error {
	// Reject zero or negative limits that would immediately fail execution.
	if l.TimeoutMs != nil && *l.TimeoutMs == 0 {
		return errors.New("timeout_ms must be greater than zero")
	}
	if l.SliceMs != nil && *l.SliceMs == 0 {
		return errors.New("slice_ms must be greater than zero")
	}
	if l.MaxHeapBytes != nil && *l.MaxHeapBytes == 0 {
		return errors.New("max_heap_bytes must be greater than zero")
	}
	if l.MaxSourceBytes != nil && *l.MaxSourceBytes <= 0 {
		return errors.New("max_source_bytes must be greater than zero")
	}
	return nil
}

// SourceLimit returns the maximum allowed module source size in bytes (0 means unlimited).
func (l Limits) SourceLimit() int {
	if l.MaxSourceBytes == nil {
		return 0
	}
	return *l.MaxSourceBytes
}

// AllocatedBytes breaks down approximate memory usage for a session.
type AllocatedBytes struct {
	HeapBytes      int
	TableBytes     int
	SharedBytes    int
	LiveStoreBytes int
	TotalBytes     int
}

// Data represents a host-crossing value passed to or returned from Session.Call.
type Data any

// Code represents source or precompiled code used to start a session.
type Code struct {
	Source string
	Name   string
	Module *CompiledModule
}

// CompiledModule holds a compiled module ready to be merged into a VM.
type CompiledModule struct {
	Name   string
	Source string
	Hash   uint64
	Entry  func(vm *VM) (Value, *Value)
}

// ProgramOptions configures a new Session or LiveSession.
type ProgramOptions struct {
	Limits   *Limits
	Metadata map[string]string
}

// Outcome is the result of a durable session call or module evaluation.
type Outcome struct {
	Value     Data
	Err       *Diagnostic
	Warnings  []string
	Logs      []string
	Truncated bool
	Metadata  map[string]string
}

// ValueKind tags a VM Value.
type ValueKind uint8

const (
	KindUndef ValueKind = iota
	KindUninit
	KindNull
	KindBool
	KindNum
	KindStr
	KindSym
	KindBig
	KindObj
)

// Value is the internal tagged VM value representation.
type Value struct {
	Kind ValueKind
	Bool bool
	Num  float64
	ID   uint32
}

// ValueUndef returns the undefined value.
func ValueUndef() Value { return Value{Kind: KindUndef} }

// ValueUninit returns the uninitialized (TDZ) sentinel value.
func ValueUninit() Value { return Value{Kind: KindUninit} }

// ValueNull returns the null value.
func ValueNull() Value { return Value{Kind: KindNull} }

// ValueBool returns a boolean value.
func ValueBool(b bool) Value { return Value{Kind: KindBool, Bool: b} }

// ValueNum returns a number value.
func ValueNum(n float64) Value { return Value{Kind: KindNum, Num: n} }

// ValueStr returns a string value referring to the string table entry id.
func ValueStr(id StrID) Value { return Value{Kind: KindStr, ID: uint32(id)} }

// ValueSym returns a symbol value referring to atom id.
func ValueSym(id Atom) Value { return Value{Kind: KindSym, ID: uint32(id)} }

// ValueBig returns a BigInt value referring to the bigint table entry id.
func ValueBig(id BigID) Value { return Value{Kind: KindBig, ID: uint32(id)} }

// ValueObj returns an object value referring to heap object id.
func ValueObj(id ObjID) Value { return Value{Kind: KindObj, ID: uint32(id)} }

// NumToString formats a float64 following JavaScript Number.prototype.toString rules.
func NumToString(n float64) string {
	switch {
	case math.IsNaN(n):
		return "NaN"
	case math.IsInf(n, 1):
		return "Infinity"
	case math.IsInf(n, -1):
		return "-Infinity"
	case n == 0:
		return "0"
	default:
		return strconv.FormatFloat(n, 'g', -1, 64)
	}
}

// String helper functions mirroring unpaired-surrogate boundary handling.
const surrogateMark = "\uFFFD"

// HasMark reports whether s contains a surrogate-encoding marker.
func HasMark(s string) bool {
	return !utf8.ValidString(s)
}

// ExternalText normalizes host-supplied text for internal VM storage.
func ExternalText(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	return strings.ToValidUTF8(s, surrogateMark)
}

// HostText converts internal VM text to valid UTF-8 for the host.
func HostText(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	return strings.ToValidUTF8(s, surrogateMark)
}

// AtomBuf stores interned string metadata.
type AtomBuf struct {
	Text  string
	ASCII bool
}

// AtomTable interns strings to compact Atom IDs.
type AtomTable struct {
	Bufs []AtomBuf
	Map  map[string]Atom
}

// NewAtomTable creates an AtomTable with well-known symbol slots reserved.
func NewAtomTable() *AtomTable {
	bufs := make([]AtomBuf, int(SymLast)+1)
	bufs[0] = AtomBuf{Text: "", ASCII: true}
	for i := 1; i < len(bufs); i++ {
		bufs[i] = AtomBuf{Text: fmt.Sprintf("Symbol(%d)", i), ASCII: true}
	}
	return &AtomTable{
		Bufs: bufs,
		Map:  make(map[string]Atom),
	}
}

// Intern returns the Atom for s, allocating a new entry if needed.
func (t *AtomTable) Intern(s string) Atom {
	// Return existing atom if present, otherwise append a new entry and record ASCII status.
	if a, ok := t.Map[s]; ok {
		return a
	}
	a := Atom(len(t.Bufs))
	t.Bufs = append(t.Bufs, AtomBuf{Text: s, ASCII: isASCII(s)})
	t.Map[s] = a
	return a
}

// Text returns the string associated with atom a.
func (t *AtomTable) Text(a Atom) string {
	if int(a) < len(t.Bufs) {
		return t.Bufs[a].Text
	}
	return ""
}

// Index parses a canonical non-negative array index key (0 .. MaxArrayLen-1).
func (t *AtomTable) Index(a Atom) (uint32, bool) {
	s := t.Text(a)
	if len(s) == 0 || (len(s) > 1 && s[0] == '0') {
		return 0, false
	}
	n, err := strconv.ParseUint(s, 10, 32)
	if err != nil || n >= MaxArrayLen {
		return 0, false
	}
	return uint32(n), true
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// ObjKind classifies heap objects.
type ObjKind uint8

const (
	ObjOrdinary ObjKind = iota
	ObjArray
	ObjClosure
	ObjNative
	ObjBound
	ObjPromise
	ObjBytes
	ObjDate
	ObjRegExp
	ObjMap
	ObjSet
	ObjWeakMap
	ObjWeakSet
	ObjError
	ObjHostItems
	ObjArguments
)

// BytesElemKind classifies typed arrays, ArrayBuffers, and DataViews.
type BytesElemKind uint8

const (
	ElemUint8 BytesElemKind = iota
	ElemInt32
	ElemFloat64
	ElemArrayBuffer
	ElemDataView
)

// HasElements reports whether this byte view has indexed typed-array elements.
func (k BytesElemKind) HasElements() bool {
	return k == ElemUint8 || k == ElemInt32 || k == ElemFloat64
}

// Name returns the JavaScript constructor name for this byte view kind.
func (k BytesElemKind) Name() string {
	switch k {
	case ElemUint8:
		return "Uint8Array"
	case ElemInt32:
		return "Int32Array"
	case ElemFloat64:
		return "Float64Array"
	case ElemArrayBuffer:
		return "ArrayBuffer"
	case ElemDataView:
		return "DataView"
	default:
		return "Bytes"
	}
}

// BytesData holds backing bytes for a typed array, ArrayBuffer, or DataView.
type BytesData struct {
	Elem BytesElemKind
	Len  int
	Buf  []byte
}

// FuncProto describes a compiled function or module entry.
type FuncProto struct {
	Name  Atom
	Entry func(vm *VM, this Value, args []Value) (Value, *Value)
}

// ClosureData represents a JS closure object.
type ClosureData struct {
	Proto *FuncProto
	This  Value
}

// NativeData represents a native or host-backed JS function object.
type NativeData struct {
	Name    Atom
	FnIndex int
	Direct  func(vm *VM, this Value, args []Value) (Value, *Value)
}

// RegExpData holds a RegExp's pattern and flags.
type RegExpData struct {
	Source string
	Flags  string
}

// Prop is a single property slot on an object.
type Prop struct {
	Key    Atom
	Flags  uint8
	Val    Value
	Getter Value
	Setter Value
}

// Obj is a heap-allocated JavaScript object.
type Obj struct {
	Proto     *ObjID
	Flags     uint16
	Kind      ObjKind
	Props     []Prop
	Items     []Value
	Closure   *ClosureData
	Native    *NativeData
	Bytes     *BytesData
	DateMs    float64
	RegExp    *RegExpData
	MapLive   int
	HostHooks [3]Value // [get, set, delete] for ObjHostItems
	Marked    bool
	Freed     bool
}

// PropFind returns a pointer to the own property matching key, or nil.
func (o *Obj) PropFind(key Atom) *Prop {
	for i := range o.Props {
		if o.Props[i].Key == key {
			return &o.Props[i]
		}
	}
	return nil
}

// GCPhase models incremental garbage collection phases.
type GCPhase uint8

const (
	GCIdle GCPhase = iota
	GCMark
	GCSweepWeak
	GCSweep
	GCTrim
)

// Heap stores all VM objects and incremental GC state.
type Heap struct {
	Objs        []Obj
	Marking     bool
	Phase       GCPhase
	SweepCursor int
	Debt        int
	LiveCount   int
	Used        int
}

// CPUMeter tracks per-entry CPU time.
type CPUMeter struct {
	EnteredAt time.Time
	Active    bool
	Total     time.Duration
}

// Enter starts metering at the current time.
func (c *CPUMeter) Enter() {
	c.EnteredAt = time.Now()
	c.Active = true
}

// EnterAt starts metering at the given time.
func (c *CPUMeter) EnterAt(now time.Time) {
	c.EnteredAt = now
	c.Active = true
}

// Leave stops metering, adding the elapsed time to Total when accumulate is true.
func (c *CPUMeter) Leave(accumulate bool) {
	if c.Active && accumulate {
		c.Total += time.Since(c.EnteredAt)
	}
	c.Active = false
}

// Reset stops metering and clears the accumulated Total.
func (c *CPUMeter) Reset() {
	c.Active = false
	c.Total = 0
}

// SliceMeter tracks per-slice execution time.
type SliceMeter struct {
	StartedAt time.Time
}

// HeapMeter tracks dynamic heap usage against max_heap_bytes.
type HeapMeter struct {
	Limit   uint64
	Charged uint64
}

// SavedHeapMeter preserves previous heap meter state across EnterWith.
type SavedHeapMeter struct {
	Prev *HeapMeter
}

// CalleeKind identifies how a host function entry is dispatched.
type CalleeKind uint8

const (
	CalleeDirect CalleeKind = iota
	CalleeLocal
)

// FnEntry stores a registered host function in the VM host table.
type FnEntry struct {
	Kind        CalleeKind
	Direct      DirectFn
	LiveID      uint64
	Slot        uint32
	Generation  uint32
	Label       string
	Reclaimable bool
}

// UnhandledRejection records an unhandled rejected promise.
type UnhandledRejection struct {
	Promise ObjID
	Reason  Value
}

// HostState holds host-side tables, meters, logs, and offload state on a VM.
type HostState struct {
	Functions          []FnEntry
	Logs               []string
	Unhandled          []UnhandledRejection
	Steps              uint64
	NextCallID         uint64
	SyncDepth          int
	SuspendGuards      int
	StreamingResponses int
	Offload            *Offload
	HeapBytes          uint64
	Metadata           map[string]string
}

// OffloadState returns the VM's offload state, initializing it on demand.
func (h *HostState) OffloadState() *Offload {
	if h.Offload == nil {
		h.Offload = &Offload{}
	}
	return h.Offload
}

// NextCall allocates a monotonically increasing host call ID.
func (h *HostState) NextCall() uint64 {
	h.NextCallID++
	return h.NextCallID
}

// EnterSync records entry into a watched synchronous host call.
func (h *HostState) EnterSync(_ uint64, _ string) {
	h.SyncDepth++
}

// LeaveSync records exit from a watched synchronous host call.
func (h *HostState) LeaveSync() {
	if h.SyncDepth > 0 {
		h.SyncDepth--
	}
}

// ReadResult is the outcome of reading a property or element from an object.
type ReadResult struct {
	IsGetter bool
	Val      Value
}

// WellKnownNames caches frequently used atom keys.
type WellKnownNames struct {
	Name    Atom
	Message Atom
	Length  Atom
}

// VM is the execution engine instance owned by a Session or LiveSession.
type VM struct {
	Heap            Heap
	Atoms           *AtomTable
	BigInts         []string
	Names           WellKnownNames
	Globals         []Value
	GlobalNames     []Atom
	GlobalMap       map[Atom]Value
	ResolvedGlobals map[Atom]struct{}
	Host            HostState
	Limits          Limits
	Fatal           *Diagnostic
	Session         *SessionState
	Live            *LiveRoots
	ObjectIDs       *ObjIds
	CPU             *CPUMeter
	Slice           *SliceMeter
	HeapMeter       *HeapMeter
	PendingJobs     []func(*VM)
	Suspended       bool
	Protos          []*FuncProto
	LoadedModules   []*CompiledModule
	LazyLoaded      uint32
	HostGlobals     map[string]func(*VM) Value
	BuiltinGlobals  map[string]func(*VM) Value
	Start           time.Time
	StackBudget     int
	ErrorProto      ObjID
	TypeErrorProto  ObjID
	SyntaxErrProto  ObjID
	RangeErrProto   ObjID
	FunctionProto   ObjID
	ObjectProto     ObjID
	ArrayProto      ObjID
	BuildID         string
	BytecodeHash    uint64
	OnContinue      func(*VM)
	OnDrive         func(*VM)
}

// NewVM initializes a fresh VM with core prototypes and tables.
func NewVM(limits Limits) *VM {
	atoms := NewAtomTable()
	vm := &VM{
		Atoms:           atoms,
		GlobalMap:       make(map[Atom]Value),
		ResolvedGlobals: make(map[Atom]struct{}),
		Limits:          limits,
		Host: HostState{
			Metadata: make(map[string]string),
		},
		HostGlobals:    make(map[string]func(*VM) Value),
		BuiltinGlobals: make(map[string]func(*VM) Value),
		StackBudget:    RunStackBudget,
		BuildID:        "isojs-go-1",
	}
	vm.Names = WellKnownNames{
		Name:    atoms.Intern("name"),
		Message: atoms.Intern("message"),
		Length:  atoms.Intern("length"),
	}
	vm.ObjectProto = vm.Alloc(Obj{Kind: ObjOrdinary})
	vm.ArrayProto = vm.Alloc(Obj{Proto: &vm.ObjectProto, Kind: ObjOrdinary})
	vm.FunctionProto = vm.Alloc(Obj{Proto: &vm.ObjectProto, Kind: ObjOrdinary})
	vm.ErrorProto = vm.allocErrorProto("Error")
	vm.TypeErrorProto = vm.allocErrorProto("TypeError")
	vm.SyntaxErrProto = vm.allocErrorProto("SyntaxError")
	vm.RangeErrProto = vm.allocErrorProto("RangeError")
	if limits.MaxHeapBytes != nil {
		vm.HeapMeter = &HeapMeter{Limit: *limits.MaxHeapBytes}
	}
	if limits.Clock == ClockThreadCPU {
		vm.CPU = &CPUMeter{}
	}
	if limits.SliceMs != nil {
		vm.Slice = &SliceMeter{}
	}
	return vm
}

func (vm *VM) allocErrorProto(name string) ObjID {
	id := vm.Alloc(Obj{Proto: &vm.ObjectProto, Kind: ObjOrdinary})
	vm.Heap.Objs[id].Props = append(vm.Heap.Objs[id].Props, Prop{
		Key:   vm.Names.Name,
		Flags: PropWritable | PropConfigurable,
		Val:   vm.StringOfStr(name),
	})
	return id
}

// Alloc allocates a new object on the VM heap and returns its ObjID.
func (vm *VM) Alloc(o Obj) ObjID {
	if vm.Heap.Marking {
		o.Marked = true
	}
	id := ObjID(len(vm.Heap.Objs))
	vm.Heap.Objs = append(vm.Heap.Objs, o)
	vm.Heap.LiveCount++
	vm.Heap.Used++
	vm.Heap.Debt++
	if vm.HeapMeter != nil {
		vm.ChargeHeap(objHeaderBytes)
	}
	return id
}

// NewObject allocates an empty ordinary object.
func (vm *VM) NewObject() ObjID {
	p := vm.ObjectProto
	return vm.Alloc(Obj{Proto: &p, Kind: ObjOrdinary})
}

// NewArray allocates a dense array containing items.
func (vm *VM) NewArray(items []Value) Value {
	p := vm.ArrayProto
	copied := make([]Value, len(items))
	copy(copied, items)
	id := vm.Alloc(Obj{Proto: &p, Kind: ObjArray, Items: copied})
	return ValueObj(id)
}

// StringOfStr interns s and returns a string Value.
func (vm *VM) StringOfStr(s string) Value {
	a := vm.Atoms.Intern(s)
	return ValueStr(StrID(a))
}

// Text returns the raw text of string s.
func (vm *VM) Text(s StrID) string {
	return vm.Atoms.Text(Atom(s))
}

// BigText returns the decimal text of BigInt id.
func (vm *VM) BigText(id BigID) string {
	if int(id) < len(vm.BigInts) {
		return vm.BigInts[id]
	}
	return "0"
}

// AtomVal converts an Atom into a string Value.
func (vm *VM) AtomVal(a Atom) Value {
	return ValueStr(StrID(a))
}

// TypeOf returns the JavaScript typeof result for v.
func (vm *VM) TypeOf(v Value) string {
	switch v.Kind {
	case KindUndef, KindUninit:
		return "undefined"
	case KindNull:
		return "object"
	case KindBool:
		return "boolean"
	case KindNum:
		return "number"
	case KindStr:
		return "string"
	case KindSym:
		return "symbol"
	case KindBig:
		return "bigint"
	case KindObj:
		if vm.IsCallable(v) {
			return "function"
		}
		return "object"
	default:
		return "undefined"
	}
}

// IsCallable reports whether v is a callable function object.
func (vm *VM) IsCallable(v Value) bool {
	if v.Kind != KindObj || int(v.ID) >= len(vm.Heap.Objs) {
		return false
	}
	o := &vm.Heap.Objs[v.ID]
	if o.Freed {
		return false
	}
	return o.Kind == ObjClosure || o.Kind == ObjNative || o.Kind == ObjBound
}

// IsNamespace reports whether id refers to a module namespace object.
func (vm *VM) IsNamespace(id ObjID) bool {
	if int(id) >= len(vm.Heap.Objs) {
		return false
	}
	return vm.Heap.Objs[id].Flags&FlagNamespace != 0
}

// MakeError creates an Error object with the given prototype and message.
func (vm *VM) MakeError(proto ObjID, message string) Value {
	p := proto
	id := vm.Alloc(Obj{Proto: &p, Kind: ObjError})
	if message != "" {
		vm.Heap.Objs[id].Props = append(vm.Heap.Objs[id].Props, Prop{
			Key:   vm.Names.Message,
			Flags: PropWritable | PropConfigurable,
			Val:   vm.StringOfStr(message),
		})
	}
	return ValueObj(id)
}

// TypeErrorVal creates a TypeError object.
func (vm *VM) TypeErrorVal(message string) Value {
	return vm.MakeError(vm.TypeErrorProto, message)
}

// SyntaxErrorVal creates a SyntaxError object.
func (vm *VM) SyntaxErrorVal(message string) Value {
	return vm.MakeError(vm.SyntaxErrProto, message)
}

// RangeErrorVal creates a RangeError object.
func (vm *VM) RangeErrorVal(message string) Value {
	return vm.MakeError(vm.RangeErrProto, message)
}

// ChargeHeap adds bytes to the active heap meter, setting a fatal MemoryLimit if exceeded.
func (vm *VM) ChargeHeap(bytes uint64) {
	if vm.HeapMeter == nil {
		return
	}
	vm.HeapMeter.Charged += bytes
	if vm.HeapMeter.Limit > 0 && vm.HeapMeter.Charged > vm.HeapMeter.Limit {
		if vm.Fatal == nil {
			vm.Fatal = &Diagnostic{
				Kind:    DiagnosticMemoryLimit,
				Message: "Memory limit exceeded.",
			}
		}
	}
}

// ChargeProps charges for newly added object properties.
func (vm *VM) ChargeProps(id ObjID, beforeLen int) {
	if vm.HeapMeter == nil || int(id) >= len(vm.Heap.Objs) {
		return
	}
	afterLen := len(vm.Heap.Objs[id].Props)
	if afterLen > beforeLen {
		vm.ChargeHeap(uint64(afterLen-beforeLen) * propSlotBytes)
	}
}

// ChargeElements charges for newly appended array elements.
func (vm *VM) ChargeElements(count int) {
	if vm.HeapMeter != nil && count > 0 {
		vm.ChargeHeap(uint64(count) * elemSlotBytes)
	}
}

// GCShadeValue marks v as reachable when incremental marking is active (SATB barrier).
func (vm *VM) GCShadeValue(v Value) {
	if !vm.Heap.Marking || v.Kind != KindObj || int(v.ID) >= len(vm.Heap.Objs) {
		return
	}
	vm.Heap.Objs[v.ID].Marked = true
}

// GCIsDoomed reports whether v points to a freed or un-marked object during sweep phases.
func (vm *VM) GCIsDoomed(v Value) bool {
	if v.Kind != KindObj {
		return false
	}
	if int(v.ID) >= len(vm.Heap.Objs) {
		return true
	}
	o := &vm.Heap.Objs[v.ID]
	if o.Freed {
		return true
	}
	if (vm.Heap.Phase == GCSweepWeak || vm.Heap.Phase == GCSweep) && !o.Marked {
		return true
	}
	return false
}

// GCInSweepPast reports whether GC is in the Sweep phase and has already passed id.
func (vm *VM) GCInSweepPast(id ObjID) bool {
	return vm.Heap.Phase == GCSweep && int(id) < vm.Heap.SweepCursor
}

// GCPending reports whether an incremental GC cycle is currently in progress.
func (vm *VM) GCPending() bool {
	return vm.Heap.Phase != GCIdle
}

// GCStart begins an incremental mark-sweep GC cycle.
func (vm *VM) GCStart() {
	if vm.Heap.Phase != GCIdle {
		return
	}
	for i := range vm.Heap.Objs {
		vm.Heap.Objs[i].Marked = false
	}
	vm.Heap.Marking = true
	vm.Heap.Phase = GCMark
	vm.Heap.SweepCursor = 0
	vm.markRoots()
}

func (vm *VM) markRoots() {
	coreProtos := []ObjID{
		vm.ObjectProto, vm.ArrayProto, vm.FunctionProto,
		vm.ErrorProto, vm.TypeErrorProto, vm.SyntaxErrProto, vm.RangeErrProto,
	}
	for _, id := range coreProtos {
		vm.markObj(id)
	}
	for _, v := range vm.GlobalMap {
		vm.markVal(v)
	}
	for _, v := range vm.Globals {
		vm.markVal(v)
	}
	if vm.Session != nil && vm.Session.Exports != nil {
		vm.markVal(*vm.Session.Exports)
	}
	if vm.Live != nil {
		for _, v := range vm.Live.Values() {
			vm.markVal(v)
		}
	}
	for _, u := range vm.Host.Unhandled {
		vm.markObj(u.Promise)
		vm.markVal(u.Reason)
	}
}

func (vm *VM) markVal(v Value) {
	if v.Kind == KindObj {
		vm.markObj(ObjID(v.ID))
	}
}

func (vm *VM) markObj(root ObjID) {
	// Walk reachable heap objects iteratively so deep object graphs cannot overflow the stack.
	work := []ObjID{root}
	pushVal := func(v Value) {
		if v.Kind == KindObj {
			work = append(work, ObjID(v.ID))
		}
	}
	for len(work) > 0 {
		id := work[len(work)-1]
		work = work[:len(work)-1]
		if int(id) >= len(vm.Heap.Objs) {
			continue
		}
		o := &vm.Heap.Objs[id]
		if o.Freed || o.Marked {
			continue
		}
		o.Marked = true
		if o.Proto != nil {
			work = append(work, *o.Proto)
		}
		for _, p := range o.Props {
			pushVal(p.Val)
			pushVal(p.Getter)
			pushVal(p.Setter)
		}
		for _, item := range o.Items {
			pushVal(item)
		}
		if o.Kind == ObjHostItems {
			for _, h := range o.HostHooks {
				pushVal(h)
			}
		}
		if o.Kind == ObjClosure && o.Closure != nil {
			pushVal(o.Closure.This)
		}
	}
}

// GCStepOne advances the incremental GC by one bounded step and reports whether it returned to Idle.
func (vm *VM) GCStepOne() bool {
	const sweepChunk = 256
	switch vm.Heap.Phase {
	case GCIdle:
		return true
	case GCMark:
		vm.markRoots()
		vm.Heap.Marking = false
		vm.Heap.Phase = GCSweepWeak
		return false
	case GCSweepWeak:
		vm.Heap.Phase = GCSweep
		vm.Heap.SweepCursor = 0
		return false
	case GCSweep:
		end := vm.Heap.SweepCursor + sweepChunk
		if end > len(vm.Heap.Objs) {
			end = len(vm.Heap.Objs)
		}
		var reclaimed []reclaimedLocalFn
		for i := vm.Heap.SweepCursor; i < end; i++ {
			o := &vm.Heap.Objs[i]
			if o.Freed || o.Marked {
				continue
			}
			o.Freed = true
			if vm.Heap.LiveCount > 0 {
				vm.Heap.LiveCount--
			}
			if vm.ObjectIDs != nil {
				vm.ObjectIDs.Forget(ObjID(i))
			}
			if o.Kind == ObjNative && o.Native != nil && o.Native.FnIndex >= 0 && o.Native.FnIndex < len(vm.Host.Functions) {
				entry := &vm.Host.Functions[o.Native.FnIndex]
				if entry.Reclaimable && entry.Kind == CalleeLocal {
					reclaimed = append(reclaimed, reclaimedLocalFn{
						liveID:     entry.LiveID,
						slot:       entry.Slot,
						generation: entry.Generation,
					})
					entry.Reclaimable = false
					if vm.Live != nil {
						vm.Live.fnFree = append(vm.Live.fnFree, o.Native.FnIndex)
					}
				}
			}
			// Release payload references so swept slots do not pin Go heap memory.
			o.Proto = nil
			o.Props = nil
			o.Items = nil
			o.Bytes = nil
			o.Closure = nil
			o.Native = nil
			o.RegExp = nil
			o.HostHooks = [3]Value{}
		}
		if len(reclaimed) > 0 {
			reclaimLocalFns(reclaimed)
		}
		vm.Heap.SweepCursor = end
		if vm.Heap.SweepCursor >= len(vm.Heap.Objs) {
			vm.Heap.Phase = GCTrim
		}
		return false
	case GCTrim:
		vm.Heap.Phase = GCIdle
		vm.Heap.Debt = 0
		return true
	default:
		vm.Heap.Phase = GCIdle
		return true
	}
}

// GCStepBounded runs at most one bounded incremental GC step when a cycle is running or due.
func (vm *VM) GCStepBounded() {
	if vm.Heap.Phase == GCIdle {
		if vm.Heap.Debt >= gcDebtThreshold {
			vm.GCStart()
		} else {
			return
		}
	}
	vm.GCStepOne()
}

// GCCollectFull finishes any active cycle and runs one complete collection cycle to Idle.
func (vm *VM) GCCollectFull() {
	if vm.Heap.Phase != GCIdle {
		for !vm.GCStepOne() {
		}
	}
	vm.GCStart()
	for !vm.GCStepOne() {
	}
}

// GCLiveExit performs bounded exit GC after a LiveSession.Enter call.
func (vm *VM) GCLiveExit(usedBefore int) {
	allocated := vm.Heap.Used - usedBefore
	if vm.Heap.Phase == GCIdle && allocated < gcDebtThreshold {
		return
	}
	vm.GCStepBounded()
}

// ObjectID returns an ABA-safe unique identity for a live heap object.
func (vm *VM) ObjectID(id ObjID) (uint64, bool) {
	if int(id) >= len(vm.Heap.Objs) || vm.GCIsDoomed(ValueObj(id)) {
		return 0, false
	}
	if vm.ObjectIDs == nil {
		vm.ObjectIDs = NewObjIds()
	}
	return vm.ObjectIDs.GetOrAssign(id), true
}

// OpRead reads property key from target v, walking the prototype chain and handling getters / HostItems.
func (vm *VM) OpRead(v Value, key Atom) (ReadResult, *Value) {
	if v.Kind == KindUndef || v.Kind == KindUninit || v.Kind == KindNull {
		errVal := vm.TypeErrorVal(fmt.Sprintf("Cannot read properties of %s (reading '%s')", vm.TypeOf(v), vm.Atoms.Text(key)))
		return ReadResult{}, &errVal
	}
	if v.Kind != KindObj || int(v.ID) >= len(vm.Heap.Objs) {
		return ReadResult{Val: ValueUndef()}, nil
	}
	id := ObjID(v.ID)
	o := &vm.Heap.Objs[id]

	// Handle dense array length and integer element reads directly.
	if o.Kind == ObjArray && key == vm.Names.Length {
		return ReadResult{Val: ValueNum(float64(len(o.Items)))}, nil
	}
	if o.Kind == ObjArray {
		if idx, ok := vm.Atoms.Index(key); ok {
			if int(idx) < len(o.Items) && o.Items[idx].Kind != KindUninit {
				return ReadResult{Val: o.Items[idx]}, nil
			}
			return ReadResult{Val: ValueUndef()}, nil
		}
	}
	cur := &id
	for hops := 0; cur != nil && hops < maxProtoHops; hops++ {
		if int(*cur) >= len(vm.Heap.Objs) {
			break
		}
		obj := &vm.Heap.Objs[*cur]
		if p := obj.PropFind(key); p != nil {
			if p.Flags&PropAccessor != 0 {
				if p.Getter.Kind == KindUndef || p.Getter.Kind == KindUninit {
					return ReadResult{Val: ValueUndef()}, nil
				}
				return ReadResult{IsGetter: true, Val: p.Getter}, nil
			}
			return ReadResult{Val: p.Val}, nil
		}
		cur = obj.Proto
	}
	if o.Kind == ObjHostItems && key > SymLast && vm.IsCallable(o.HostHooks[0]) {
		res, errVal := vm.Call(o.HostHooks[0], v, []Value{vm.AtomVal(key), ValueBool(false)})
		if errVal != nil {
			return ReadResult{}, errVal
		}
		return ReadResult{Val: res}, nil
	}
	return ReadResult{Val: ValueUndef()}, nil
}

// OpWrite writes property key on target v, checking extensibility/writability and returning any setter to invoke.
func (vm *VM) OpWrite(v Value, key Atom, val Value) (*Value, *Value) {
	if v.Kind != KindObj || int(v.ID) >= len(vm.Heap.Objs) {
		errVal := vm.TypeErrorVal(fmt.Sprintf("Cannot set properties of %s", vm.TypeOf(v)))
		return nil, &errVal
	}
	id := ObjID(v.ID)
	o := &vm.Heap.Objs[id]
	if p := o.PropFind(key); p != nil {
		if p.Flags&PropAccessor != 0 {
			if p.Setter.Kind == KindUndef || p.Setter.Kind == KindUninit {
				errVal := vm.TypeErrorVal(fmt.Sprintf("Cannot set property %s which has only a getter", vm.Atoms.Text(key)))
				return nil, &errVal
			}
			s := p.Setter
			return &s, nil
		}
		if p.Flags&PropWritable == 0 || o.Flags&FlagFrozen != 0 {
			errVal := vm.TypeErrorVal(fmt.Sprintf("Cannot assign to read only property '%s'", vm.Atoms.Text(key)))
			return nil, &errVal
		}
		vm.GCShadeValue(val)
		p.Val = val
		return nil, nil
	}
	if o.Kind == ObjHostItems && key > SymLast && vm.IsCallable(o.HostHooks[1]) {
		_, errVal := vm.Call(o.HostHooks[1], v, []Value{vm.AtomVal(key), val, ValueBool(false)})
		if errVal != nil {
			return nil, errVal
		}
		return nil, nil
	}
	if o.Flags&(FlagFrozen|FlagSealed|FlagNonExtensible) != 0 {
		errVal := vm.TypeErrorVal(fmt.Sprintf("Cannot add property %s, object is not extensible", vm.Atoms.Text(key)))
		return nil, &errVal
	}
	vm.GCShadeValue(val)
	o.Props = append(o.Props, Prop{
		Key:   key,
		Flags: PropEnumerable | PropWritable | PropConfigurable,
		Val:   val,
	})
	return nil, nil
}

// OpReadElem reads an indexed element from v.
func (vm *VM) OpReadElem(v Value, key Value) (ReadResult, *Value) {
	if v.Kind != KindObj || int(v.ID) >= len(vm.Heap.Objs) {
		errVal := vm.TypeErrorVal("Cannot read element of non-object")
		return ReadResult{}, &errVal
	}
	o := &vm.Heap.Objs[v.ID]
	if key.Kind == KindNum && key.Num >= 0 && key.Num <= MaxArrayLen && key.Num == math.Trunc(key.Num) {
		idx := uint32(key.Num)
		switch o.Kind {
		case ObjArray:
			if int(idx) < len(o.Items) && o.Items[idx].Kind != KindUninit {
				return ReadResult{Val: o.Items[idx]}, nil
			}
			return ReadResult{Val: ValueUndef()}, nil
		case ObjBytes:
			if o.Bytes != nil && o.Bytes.Elem == ElemUint8 && int(idx) < len(o.Bytes.Buf) {
				return ReadResult{Val: ValueNum(float64(o.Bytes.Buf[idx]))}, nil
			}
			return ReadResult{Val: ValueUndef()}, nil
		case ObjHostItems:
			if vm.IsCallable(o.HostHooks[0]) {
				res, errVal := vm.Call(o.HostHooks[0], v, []Value{vm.StringOfStr(strconv.FormatUint(uint64(idx), 10)), ValueBool(true)})
				if errVal != nil {
					return ReadResult{}, errVal
				}
				return ReadResult{Val: res}, nil
			}
		}
	}
	atom := vm.Atoms.Intern(FormatValReadonly(vm, key))
	return vm.OpRead(v, atom)
}

// OpWriteElem writes an indexed element on v.
func (vm *VM) OpWriteElem(v Value, key Value, val Value) (*Value, *Value) {
	if v.Kind != KindObj || int(v.ID) >= len(vm.Heap.Objs) {
		errVal := vm.TypeErrorVal("Cannot write element of non-object")
		return nil, &errVal
	}
	o := &vm.Heap.Objs[v.ID]
	if key.Kind == KindNum && key.Num >= 0 && key.Num <= MaxArrayLen && key.Num == math.Trunc(key.Num) {
		idx := uint32(key.Num)
		switch o.Kind {
		case ObjArray:
			if o.Flags&FlagFrozen != 0 {
				errVal := vm.TypeErrorVal("Cannot assign to frozen array")
				return nil, &errVal
			}
			if int(idx) >= len(o.Items) {
				if o.Flags&(FlagSealed|FlagNonExtensible) != 0 {
					errVal := vm.TypeErrorVal("Cannot add element to non-extensible array")
					return nil, &errVal
				}
				oldLen := len(o.Items)
				newLen := int(idx) + 1
				o.Items = slices.Grow(o.Items, newLen-oldLen)[:newLen]
				for i := oldLen; i < newLen; i++ {
					o.Items[i] = ValueUninit()
				}
				vm.ChargeElements(newLen - oldLen)
			}
			vm.GCShadeValue(val)
			o.Items[idx] = val
			return nil, nil
		case ObjBytes:
			if o.Bytes != nil && o.Bytes.Elem == ElemUint8 && int(idx) < len(o.Bytes.Buf) {
				var b byte
				if val.Kind == KindNum {
					b = byte(int64(val.Num))
				}
				o.Bytes.Buf[idx] = b
				return nil, nil
			}
			return nil, nil
		case ObjHostItems:
			if vm.IsCallable(o.HostHooks[1]) {
				_, errVal := vm.Call(o.HostHooks[1], v, []Value{vm.StringOfStr(strconv.FormatUint(uint64(idx), 10)), val, ValueBool(true)})
				if errVal != nil {
					return nil, errVal
				}
				return nil, nil
			}
		}
	}
	atom := vm.Atoms.Intern(FormatValReadonly(vm, key))
	return vm.OpWrite(v, atom, val)
}

// RejectCircular rejects creating a direct reference cycle from container id to val.
func (vm *VM) RejectCircular(id ObjID, val Value, context string) *Value {
	if val.Kind != KindObj {
		return nil
	}
	if ObjID(val.ID) == id {
		errVal := vm.TypeErrorVal("Circular reference in " + context)
		return &errVal
	}
	return nil
}

// OwnKeys returns the own enumerable string keys of obj in JS property order.
func (vm *VM) OwnKeys(id ObjID) []Atom {
	if int(id) >= len(vm.Heap.Objs) {
		return nil
	}
	o := &vm.Heap.Objs[id]
	if o.Freed {
		return nil
	}
	var keys []Atom
	if o.Kind == ObjArray {
		for i, item := range o.Items {
			if item.Kind != KindUninit {
				keys = append(keys, vm.Atoms.Intern(strconv.Itoa(i)))
			}
		}
	}
	for _, p := range o.Props {
		if p.Flags&PropEnumerable == 0 || p.Key <= SymLast {
			continue
		}
		keys = append(keys, p.Key)
	}
	return keys
}

// Call invokes a callable Value synchronously.
func (vm *VM) Call(fn Value, this Value, args []Value) (Value, *Value) {
	if vm.Fatal != nil {
		u := ValueUndef()
		return ValueUndef(), &u
	}
	vm.Host.Steps++
	if vm.Limits.MaxSteps != nil && vm.Host.Steps > *vm.Limits.MaxSteps {
		vm.Fatal = &Diagnostic{Kind: DiagnosticTimeout, Message: "Step limit exceeded."}
		u := ValueUndef()
		return ValueUndef(), &u
	}
	if !vm.IsCallable(fn) {
		errVal := vm.TypeErrorVal("Value is not a function")
		return ValueUndef(), &errVal
	}
	o := &vm.Heap.Objs[fn.ID]
	switch o.Kind {
	case ObjClosure:
		if o.Closure != nil && o.Closure.Proto != nil && o.Closure.Proto.Entry != nil {
			return o.Closure.Proto.Entry(vm, this, args)
		}
		return ValueUndef(), nil
	case ObjNative:
		if o.Native != nil {
			if o.Native.Direct != nil {
				return o.Native.Direct(vm, this, args)
			}
			if o.Native.FnIndex >= 0 && o.Native.FnIndex < len(vm.Host.Functions) {
				entry := vm.Host.Functions[o.Native.FnIndex]
				switch entry.Kind {
				case CalleeDirect:
					return CallDirect(vm, entry.Direct, this, args, entry.Label)
				case CalleeLocal:
					return CallLocal(vm, entry.LiveID, entry.Slot, entry.Generation, this, args, entry.Label)
				}
			}
		}
		return ValueUndef(), nil
	default:
		return ValueUndef(), nil
	}
}

// LoadModule registers a compiled module's entry prototype and returns its index.
func (vm *VM) LoadModule(m *CompiledModule) (int, *Value) {
	if m == nil {
		errVal := vm.TypeErrorVal("nil module")
		return 0, &errVal
	}
	vm.LoadedModules = append(vm.LoadedModules, m)
	idx := len(vm.Protos)
	vm.Protos = append(vm.Protos, &FuncProto{
		Name: vm.Atoms.Intern(m.Name),
		Entry: func(vm *VM, _ Value, _ []Value) (Value, *Value) {
			if m.Entry != nil {
				return m.Entry(vm)
			}
			return ValueUndef(), nil
		},
	})
	return idx, nil
}

// EnterHeapLimit installs a temporary heap limit for an EnterWith call.
func (vm *VM) EnterHeapLimit(limit *uint64) SavedHeapMeter {
	saved := SavedHeapMeter{Prev: vm.HeapMeter}
	if limit != nil {
		charged := uint64(0)
		if vm.HeapMeter != nil {
			charged = vm.HeapMeter.Charged
		}
		vm.HeapMeter = &HeapMeter{Limit: *limit, Charged: charged}
	} else {
		vm.HeapMeter = nil
	}
	return saved
}

// RestoreHeapLimit restores the previous heap meter after EnterWith.
func (vm *VM) RestoreHeapLimit(saved SavedHeapMeter) {
	vm.HeapMeter = saved.Prev
}

// DrainJobs runs all queued microtask/job callbacks until none remain or a fatal error occurs.
func (vm *VM) DrainJobs() {
	for len(vm.PendingJobs) > 0 && vm.Fatal == nil {
		job := vm.PendingJobs[0]
		vm.PendingJobs = vm.PendingJobs[1:]
		job(vm)
	}
}

// MeasureHeapBytes estimates live reachable heap bytes in the max_heap_bytes model.
func (vm *VM) MeasureHeapBytes() uint64 {
	var total uint64
	for i := range vm.Heap.Objs {
		o := &vm.Heap.Objs[i]
		if o.Freed {
			continue
		}
		total += objHeaderBytes + uint64(len(o.Props)*propSlotBytes) + uint64(len(o.Items)*elemSlotBytes)
		if o.Bytes != nil {
			total += uint64(len(o.Bytes.Buf))
		}
	}
	return total
}

// AllocatedBytes computes approximate heap and VM-table bytes for this VM.
func (vm *VM) AllocatedBytes() AllocatedBytes {
	seen := make(map[uintptr]struct{})
	return vm.AllocatedBytesDedup(seen)
}

// AllocatedBytesDedup computes approximate bytes, deduplicating shared structures via seenShared.
func (vm *VM) AllocatedBytesDedup(seenShared map[uintptr]struct{}) AllocatedBytes {
	heapBytes := int(vm.MeasureHeapBytes())
	tableBytes := len(vm.Atoms.Bufs)*atomBufEntryBytes + len(vm.GlobalMap)*globalMapEntryBytes + len(vm.Globals)*globalSlotBytes
	if vm.Live != nil {
		tableBytes += vm.Live.TableBytes()
	}
	if vm.ObjectIDs != nil {
		tableBytes += vm.ObjectIDs.TableBytes()
	}

	// Deduplicate loaded module memory across sessions sharing the same compiled modules.
	sharedBytes := 0
	for _, m := range vm.LoadedModules {
		if m == nil {
			continue
		}
		ptr := uintptr(unsafe.Pointer(m))
		if _, dup := seenShared[ptr]; !dup {
			seenShared[ptr] = struct{}{}
			sharedBytes += int(unsafe.Sizeof(*m)) + len(m.Name) + len(m.Source)
		}
	}
	liveStoreBytes := 0
	if vm.Live != nil {
		liveStoreBytes = liveStoreBytesFor(vm.Live.liveID)
	}
	return AllocatedBytes{
		HeapBytes:      heapBytes,
		TableBytes:     tableBytes,
		SharedBytes:    sharedBytes,
		LiveStoreBytes: liveStoreBytes,
		TotalBytes:     heapBytes + tableBytes + sharedBytes + liveStoreBytes,
	}
}

// TakeLogs drains and returns buffered console logs.
func (vm *VM) TakeLogs() []string {
	logs := vm.Host.Logs
	vm.Host.Logs = nil
	return logs
}

// HostSpan captures the start timestamp of a host call when wall/CPU accounting is active.
func (vm *VM) HostSpan() *time.Time {
	now := time.Now()
	return &now
}

// EndHostSpan ends a host call span.
func (vm *VM) EndHostSpan(_ *time.Time) {}

// ValueToData converts an internal VM Value into host-crossing Data.
func ValueToData(vm *VM, v Value) Data {
	return valueToData(vm, v, nil)
}

func valueToData(vm *VM, v Value, seen map[ObjID]bool) Data {
	switch v.Kind {
	case KindUndef, KindUninit, KindNull:
		return nil
	case KindBool:
		return v.Bool
	case KindNum:
		return v.Num
	case KindStr:
		return HostText(vm.Text(StrID(v.ID)))
	case KindObj:
		if int(v.ID) >= len(vm.Heap.Objs) {
			return nil
		}
		id := ObjID(v.ID)
		o := &vm.Heap.Objs[id]
		if o.Freed {
			return nil
		}
		if o.Kind == ObjBytes {
			if o.Bytes != nil {
				cp := make([]byte, len(o.Bytes.Buf))
				copy(cp, o.Bytes.Buf)
				return cp
			}
			return []byte(nil)
		}
		// Guard against circular object/array graphs while allowing shared DAG nodes.
		if seen == nil {
			seen = make(map[ObjID]bool, 8)
		}
		if seen[id] {
			return nil
		}
		seen[id] = true
		defer delete(seen, id)
		switch o.Kind {
		case ObjArray:
			out := make([]Data, len(o.Items))
			for i, item := range o.Items {
				out[i] = valueToData(vm, item, seen)
			}
			return out
		default:
			m := make(map[string]Data, len(o.Props))
			for _, p := range o.Props {
				if p.Flags&PropEnumerable != 0 && p.Key > SymLast {
					m[HostText(vm.Atoms.Text(p.Key))] = valueToData(vm, p.Val, seen)
				}
			}
			return m
		}
	default:
		return nil
	}
}

// DataToValue converts host-crossing Data into an internal VM Value.
func DataToValue(vm *VM, d Data) Value {
	switch x := d.(type) {
	case nil:
		return ValueNull()
	case bool:
		return ValueBool(x)
	case int:
		return ValueNum(float64(x))
	case int64:
		return ValueNum(float64(x))
	case float64:
		return ValueNum(x)
	case string:
		return vm.StringOfStr(ExternalText(x))
	case []byte:
		cp := make([]byte, len(x))
		copy(cp, x)
		p := vm.ObjectProto
		id := vm.Alloc(Obj{Proto: &p, Kind: ObjBytes, Bytes: &BytesData{Elem: ElemUint8, Len: len(cp), Buf: cp}})
		return ValueObj(id)
	case []Data:
		items := make([]Value, len(x))
		for i, elem := range x {
			items[i] = DataToValue(vm, elem)
		}
		return vm.NewArray(items)
	case map[string]Data:
		id := vm.NewObject()
		for k, v := range x {
			key := vm.Atoms.Intern(ExternalText(k))
			val := DataToValue(vm, v)
			vm.Heap.Objs[id].Props = append(vm.Heap.Objs[id].Props, Prop{
				Key:   key,
				Flags: PropEnumerable | PropWritable | PropConfigurable,
				Val:   val,
			})
		}
		return ValueObj(id)
	default:
		return ValueUndef()
	}
}

// Running represents an in-flight VM execution that can be offloaded to a Worker.
type Running struct {
	VM *VM
}

// Runtime configures and constructs Sessions and LiveSessions.
type Runtime struct {
	Limits         Limits
	HostGlobals    map[string]func(*VM) Value
	BuiltinGlobals map[string]func(*VM) Value
	Compiler       func(source, name string, maxSourceBytes int) (*CompiledModule, *Diagnostic)
}

// NewRuntime creates a Runtime with default limits and compiler.
func NewRuntime() *Runtime {
	return &Runtime{
		HostGlobals:    make(map[string]func(*VM) Value),
		BuiltinGlobals: make(map[string]func(*VM) Value),
		Compiler:       defaultCompileModule,
	}
}

func defaultCompileModule(source, name string, maxSourceBytes int) (*CompiledModule, *Diagnostic) {
	if maxSourceBytes > 0 && len(source) > maxSourceBytes {
		return nil, &Diagnostic{
			Kind:    DiagnosticParseError,
			Message: fmt.Sprintf("Source exceeds max_source_bytes (%d > %d)", len(source), maxSourceBytes),
		}
	}
	trimmed := strings.TrimSpace(source)
	if strings.HasPrefix(trimmed, "SYNTAX_ERROR:") {
		return nil, &Diagnostic{
			Kind:    DiagnosticParseError,
			Message: "SyntaxError: " + strings.TrimSpace(strings.TrimPrefix(trimmed, "SYNTAX_ERROR:")),
		}
	}
	return &CompiledModule{
		Name:   name,
		Source: source,
		Entry: func(vm *VM) (Value, *Value) {
			if strings.HasPrefix(trimmed, "THROW:") {
				msg := strings.TrimSpace(strings.TrimPrefix(trimmed, "THROW:"))
				errVal := vm.MakeError(vm.ErrorProto, msg)
				return ValueUndef(), &errVal
			}
			if strings.HasPrefix(trimmed, "RETURN_STR:") {
				s := strings.TrimSpace(strings.TrimPrefix(trimmed, "RETURN_STR:"))
				return vm.StringOfStr(s), nil
			}
			if strings.HasPrefix(trimmed, "RETURN_NUM:") {
				nStr := strings.TrimSpace(strings.TrimPrefix(trimmed, "RETURN_NUM:"))
				if n, err := strconv.ParseFloat(nStr, 64); err == nil {
					return ValueNum(n), nil
				}
			}
			return ValueUndef(), nil
		},
	}, nil
}

// Program manages the VM lifecycle for a Session or LiveSession.
type Program struct {
	vm *VM
	rt *Runtime
}

// NewProgram creates a Program backed by a fresh VM.
func NewProgram(rt *Runtime, code Code, opts ProgramOptions, live bool) *Program {
	limits := rt.Limits
	if opts.Limits != nil {
		limits = *opts.Limits
	}
	vm := NewVM(limits)
	for k, v := range rt.HostGlobals {
		vm.HostGlobals[k] = v
	}
	for k, v := range rt.BuiltinGlobals {
		vm.BuiltinGlobals[k] = v
	}
	for k, v := range opts.Metadata {
		vm.Host.Metadata[k] = v
	}
	vm.Session = &SessionState{}
	if live {
		vm.Live = NewLiveRoots()
	}

	// Compile (when given source) and evaluate the startup module into Session.Exports.
	p := &Program{vm: vm, rt: rt}
	mod := code.Module
	if mod == nil && code.Source != "" {
		compiler := rt.Compiler
		if compiler == nil {
			compiler = defaultCompileModule
		}
		var diag *Diagnostic
		mod, diag = compiler(code.Source, code.Name, vm.Limits.SourceLimit())
		if diag != nil {
			vm.Fatal = diag
			return p
		}
	}
	if mod != nil {
		res, errVal := evalCompiledInSession(vm, mod)
		if errVal != nil {
			vm.Fatal = &Diagnostic{Kind: DiagnosticRuntimeError, Message: FormatValReadonly(vm, *errVal)}
		} else {
			vm.Session.Exports = &res
		}
	}
	return p
}

func (p *Program) evalModule(source, name string) Outcome {
	// Reject compilation if the program has no VM or has already terminated fatally.
	vm := p.sessionVM()
	if vm == nil || vm.Fatal != nil {
		return p.driveSessionGuarded(nil)
	}
	compiler := p.rt.Compiler
	if compiler == nil {
		compiler = defaultCompileModule
	}
	compiled, diag := compiler(source, name, vm.Limits.SourceLimit())
	if diag != nil {
		return Outcome{
			Err:      diag,
			Metadata: cloneMetadata(vm.Host.Metadata),
		}
	}
	return p.driveSessionGuarded(func(vm *VM) (Value, *Value) {
		return evalCompiledInSession(vm, compiled)
	})
}

func (p *Program) sessionVM() *VM {
	if p == nil {
		return nil
	}
	return p.vm
}

func (p *Program) driveSessionGuarded(fn func(vm *VM) (Value, *Value)) Outcome {
	vm := p.sessionVM()
	if vm == nil {
		return Outcome{Err: &Diagnostic{Kind: DiagnosticExecutionFailure, Message: "session has no active VM"}}
	}
	if vm.Fatal != nil {
		return Outcome{Err: vm.Fatal, Metadata: cloneMetadata(vm.Host.Metadata)}
	}
	res, errVal := fn(vm)
	if vm.Fatal == nil {
		vm.DrainJobs()
	}
	logs := vm.TakeLogs()
	meta := cloneMetadata(vm.Host.Metadata)
	if vm.Fatal != nil {
		return Outcome{Err: vm.Fatal, Logs: logs, Metadata: meta}
	}
	if errVal != nil {
		return Outcome{
			Err:      &Diagnostic{Kind: DiagnosticRuntimeError, Message: FormatValReadonly(vm, *errVal)},
			Logs:     logs,
			Metadata: meta,
		}
	}
	return Outcome{
		Value:    ValueToData(vm, res),
		Logs:     logs,
		Metadata: meta,
	}
}

func cloneMetadata(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]string, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}
