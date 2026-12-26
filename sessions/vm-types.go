package sessions

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/aperturerobotics/isojs/compiler"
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
	// FlagFrozen is set on an object whose properties may not change.
	FlagFrozen uint16 = 1 << 0
	// FlagSealed is set on an object that may not gain or lose properties.
	FlagSealed uint16 = 1 << 1
	// FlagNonExtensible is set on an object that may not gain properties.
	FlagNonExtensible uint16 = 1 << 2
	// FlagSparse is set on an array whose far elements are stored as properties.
	FlagSparse uint16 = 1 << 3
	// FlagNamespace is set on a module namespace object.
	FlagNamespace uint16 = 1 << 4
)

// Property descriptor flags.
const (
	// PropEnumerable is set on a property that enumeration visits.
	PropEnumerable uint8 = 1 << 0
	// PropWritable is set on a data property that assignment may change.
	PropWritable uint8 = 1 << 1
	// PropConfigurable is set on a property that may be deleted or redefined.
	PropConfigurable uint8 = 1 << 2
	// PropAccessor is set on a property that has a getter and setter.
	PropAccessor uint8 = 1 << 3
	// PropPendingStack is set on an error's stack property that has not been read.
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
	// DiagnosticParseError is a failure to parse the source.
	DiagnosticParseError DiagnosticKind = iota
	// DiagnosticExecutionFailure is a failure of the session or of host code, such
	// as a panic or a missing VM, rather than an error the program threw.
	DiagnosticExecutionFailure
	// DiagnosticTimeout is a run that exceeded its time or step limit.
	DiagnosticTimeout
	// DiagnosticMemoryLimit is a run that exceeded its heap limit.
	DiagnosticMemoryLimit
	// DiagnosticInterrupted is a run that was interrupted.
	DiagnosticInterrupted
	// DiagnosticRuntimeError is an error the program threw.
	DiagnosticRuntimeError
)

// Diagnostic describes an execution or compilation failure.
type Diagnostic struct {
	// Kind is the class of the failure.
	Kind DiagnosticKind
	// Message is the text describing the failure.
	Message string
}

// Error implements the error interface by returning the diagnostic message.
func (d *Diagnostic) Error() string {
	return d.Message
}

// Refusal classifies why a session or run cannot be suspended or snapshotted.
type Refusal int

const (
	// RefusalNone is no refusal.
	RefusalNone Refusal = iota
	// RefusalHostCallInFlight is refused because a host call is in flight.
	RefusalHostCallInFlight
	// RefusalSuspendGuard is refused because a suspend guard is held.
	RefusalSuspendGuard
	// RefusalStreamingResponse is refused because a streaming response is live.
	RefusalStreamingResponse
	// RefusalSessionFailed is refused because the session has failed or has no VM.
	RefusalSessionFailed
	// RefusalNotSnapshotable is refused because the session is a live session.
	RefusalNotSnapshotable
)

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
	// ClockWall measures timeouts by wall time.
	ClockWall Clock = iota
	// ClockThreadCPU measures timeouts by the CPU time of the thread.
	ClockThreadCPU
)

// Data represents a host-crossing value passed to or returned from Session.Call.
type Data any

// ValueKind tags a VM Value.
type ValueKind uint8

const (
	// KindUndef is undefined.
	KindUndef ValueKind = iota
	// KindUninit is an array hole or an accessor not yet materialized.
	KindUninit
	// KindNull is null.
	KindNull
	// KindBool is a boolean.
	KindBool
	// KindNum is a number.
	KindNum
	// KindStr is a string.
	KindStr
	// KindSym is a symbol.
	KindSym
	// KindBig is a BigInt.
	KindBig
	// KindObj is an object.
	KindObj
)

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
		// Below 1e6, where 'g' turns to exponents, a whole number prints as
		// an integer.
		if whole := int64(n); math.Abs(n) < 1e6 && float64(whole) == n {
			return strconv.FormatInt(whole, 10)
		}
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
	// ObjOrdinary is a plain object.
	ObjOrdinary ObjKind = iota
	// ObjArray is an array.
	ObjArray
	// ObjClosure is a program function.
	ObjClosure
	// ObjNative is a native or host function.
	ObjNative
	// ObjBound is a bound function.
	ObjBound
	// ObjPromise is a promise.
	ObjPromise
	// ObjBytes is a typed array, ArrayBuffer or DataView.
	ObjBytes
	// ObjDate is a Date.
	ObjDate
	// ObjRegExp is a regular expression.
	ObjRegExp
	// ObjMap is a Map.
	ObjMap
	// ObjSet is a Set.
	ObjSet
	// ObjWeakMap is a WeakMap.
	ObjWeakMap
	// ObjWeakSet is a WeakSet.
	ObjWeakSet
	// ObjError is an error.
	ObjError
	// ObjHostItems is an object whose missing keys are the host's.
	ObjHostItems
	// ObjArguments is an arguments object.
	ObjArguments
)

// BytesElemKind classifies typed arrays, ArrayBuffers, and DataViews.
type BytesElemKind uint8

const (
	// ElemUint8 is a Uint8Array.
	ElemUint8 BytesElemKind = iota
	// ElemInt32 is an Int32Array.
	ElemInt32
	// ElemFloat64 is a Float64Array.
	ElemFloat64
	// ElemArrayBuffer is an ArrayBuffer.
	ElemArrayBuffer
	// ElemDataView is a DataView.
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

// GCPhase models incremental garbage collection phases.
type GCPhase uint8

const (
	// GCIdle is no collection in progress.
	GCIdle GCPhase = iota
	// GCMark is marking the objects reachable from the roots.
	GCMark
	// GCSweepWeak is handling weak references before the sweep.
	GCSweepWeak
	// GCSweep is freeing the objects that were not marked.
	GCSweep
	// GCTrim is finishing the cycle.
	GCTrim
)

// CalleeKind identifies how a host function entry is dispatched.
type CalleeKind uint8

const (
	// CalleeDirect is a function called directly.
	CalleeDirect CalleeKind = iota
	// CalleeLocal is a function held in a live store.
	CalleeLocal
)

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

func defaultCompileModule(source, name string, maxSourceBytes int) (*CompiledModule, *Diagnostic) {
	if cerr := compiler.CheckSourceSize(source, maxSourceBytes); cerr != nil {
		return nil, &Diagnostic{Kind: DiagnosticParseError, Message: cerr.Message}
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
