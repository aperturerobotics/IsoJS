package snapshot

import (
	"math"
	"sync"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

// HostString holds a JS string that may be either valid UTF-8 or unpaired UTF-16 code units.
type HostString struct {
	UTF8  string
	UTF16 []uint16
}

// NewHostString creates a well-formed UTF-8 HostString.
func NewHostString(s string) HostString {
	return HostString{UTF8: s}
}

// NewHostStringUTF16 creates a HostString from raw UTF-16 code units.
func NewHostStringUTF16(units []uint16) HostString {
	return HostString{UTF16: append([]uint16(nil), units...)}
}

// IsWellFormed reports whether the string contains valid UTF-8 without lone surrogates.
func (s HostString) IsWellFormed() bool {
	if len(s.UTF16) > 0 {
		return false
	}
	return utf8.ValidString(s.UTF8)
}

// String returns a lossy UTF-8 representation of the HostString.
func (s HostString) String() string {
	if len(s.UTF16) == 0 {
		return s.UTF8
	}
	return string(utf16.Decode(s.UTF16))
}

// HeapBytes returns the approximate heap allocation in bytes for the string payload.
func (s HostString) HeapBytes() uint64 {
	if len(s.UTF16) > 0 {
		return uint64(cap(s.UTF16)) * 2
	}
	return uint64(len(s.UTF8))
}

// Equal reports whether two HostStrings have identical content.
func (s HostString) Equal(other HostString) bool {
	// Compare UTF-16 code units first when either string carries raw UTF-16.
	if len(s.UTF16) != len(other.UTF16) {
		return false
	}
	for i := range s.UTF16 {
		if s.UTF16[i] != other.UTF16[i] {
			return false
		}
	}
	return s.UTF8 == other.UTF8
}

// SharedBytes wraps a mutex-guarded byte slice that may be shared across TypedArrays and VMs.
type SharedBytes struct {
	mu   sync.Mutex
	Data []byte
}

// NewSharedBytes allocates a SharedBytes buffer.
func NewSharedBytes(data []byte) *SharedBytes {
	cp := make([]byte, len(data))
	copy(cp, data)
	return &SharedBytes{Data: cp}
}

// Addr returns a stable pointer identity for deduplication across VMs.
func (sb *SharedBytes) Addr() uintptr {
	return uintptr(unsafe.Pointer(sb))
}

// TryCapacity returns the backing slice capacity without blocking if contended.
func (sb *SharedBytes) TryCapacity() uint64 {
	if sb == nil || !sb.mu.TryLock() {
		return 0
	}
	defer sb.mu.Unlock()
	return uint64(cap(sb.Data))
}

// CopyBytes returns a copy of the underlying bytes.
func (sb *SharedBytes) CopyBytes() []byte {
	// Acquire lock and return an independent copy of the shared buffer.
	if sb == nil {
		return nil
	}
	sb.mu.Lock()
	defer sb.mu.Unlock()
	out := make([]byte, len(sb.Data))
	copy(out, sb.Data)
	return out
}

// TypedArrayKind identifies a JS TypedArray element type.
type TypedArrayKind uint8

const (
	TypedInt8 TypedArrayKind = iota
	TypedUint8
	TypedUint8Clamped
	TypedInt16
	TypedUint16
	TypedInt32
	TypedUint32
	TypedFloat32
	TypedFloat64
)

// Code returns the compact wire code for the TypedArrayKind.
func (k TypedArrayKind) Code() uint8 { return uint8(k) }

// TypedArray represents a view over a SharedBytes buffer.
type TypedArray struct {
	Kind   TypedArrayKind
	Buf    *SharedBytes
	Offset int
	Length int
}

// ToBytes returns a copy of the bytes visible through this TypedArray view.
func (ta *TypedArray) ToBytes() []byte {
	// Slice the underlying buffer according to the view's offset and length.
	if ta == nil || ta.Buf == nil {
		return nil
	}
	raw := ta.Buf.CopyBytes()
	if ta.Offset >= len(raw) {
		return nil
	}
	end := len(raw)
	if ta.Length > 0 && ta.Offset+ta.Length < end {
		end = ta.Offset + ta.Length
	}
	return raw[ta.Offset:end]
}

// SnapshotHooks allows a host function to encode/decode custom values during snapshot capture/restore.
type SnapshotHooks struct {
	Encode func(owner string, v HostValue) (HostValue, error)
	Decode func(owner string, v HostValue) (HostValue, error)
}

// HostField pairs a HostString key with a HostValue.
type HostField struct {
	Key HostString
	Val HostValue
}

// HostMapEntry pairs a HostValue key with a HostValue.
type HostMapEntry struct {
	Key HostValue
	Val HostValue
}

// HostFunction describes a synchronous or async host-provided function.
type HostFunction struct {
	Name       string
	Length     uint32
	Snapshot   *SnapshotHooks
	Properties []HostField
}

// DurableFunction describes a durable host function whose in-flight state can be suspended.
type DurableFunction struct {
	Name       string
	Length     uint32
	Properties []HostField
}

// Namespace describes an opaque host namespace object.
type Namespace struct {
	Name string
}

// HostError describes a JS error crossing the host boundary.
type HostError struct {
	Name    HostString
	Message HostString
	Cause   *HostValue
	Fields  []HostField
}

// LocatedHostError creates a HostValue representing a located error with class and message.
func LocatedHostError(name, message string) HostValue {
	return HostValue{
		Kind: HostValLocated,
		Err: &HostError{
			Name:    NewHostString(name),
			Message: NewHostString(message),
		},
	}
}

// HostFailure describes a fatal runtime failure crossing the host boundary.
type HostFailure struct {
	Kind        string
	Message     HostString
	Suggestions []HostString
}

// HeapBytes returns the approximate heap allocation of a HostFailure.
func (f HostFailure) HeapBytes() uint64 {
	// Sum kind, message, and suggestions slice allocations.
	total := uint64(len(f.Kind)) + f.Message.HeapBytes()
	total += uint64(cap(f.Suggestions)) * uint64(unsafe.Sizeof(HostString{}))
	for _, s := range f.Suggestions {
		total += s.HeapBytes()
	}
	return total
}

// HostValueKind discriminates the variants of HostValue.
type HostValueKind uint8

const (
	HostValUndefined HostValueKind = iota
	HostValNull
	HostValBool
	HostValNumber
	HostValString
	HostValArray
	HostValObject
	HostValMap
	HostValSet
	HostValError
	HostValLocated
	HostValFailure
	HostValDate
	HostValRegExp
	HostValURL
	HostValSearchParams
	HostValHeaders
	HostValBytes
	HostValBuffer
	HostValTypedArray
	HostValFunction
	HostValDurable
	HostValNamespace
	HostValResponse
	HostValFunctionMarker
	HostValInterrupt
)

// HostValue represents a value crossing between the host and the JS VM.
type HostValue struct {
	Kind         HostValueKind
	Bool         bool
	Num          float64
	Str          HostString
	Array        []*HostValue // nil elements represent sparse array holes
	Object       []HostField
	Map          []HostMapEntry
	Set          []HostValue
	Err          *HostError
	Failure      *HostFailure
	RegExpSource HostString
	RegExpFlags  string
	URLHref      string
	Pairs        [][2]string
	Bytes        []byte
	TypedArr     *TypedArray
	Fn           *HostFunction
	Durable      *DurableFunction
	Namespace    *Namespace
}

// HostUndefined returns an undefined HostValue.
func HostUndefined() HostValue { return HostValue{Kind: HostValUndefined} }

// HostNull returns a null HostValue.
func HostNull() HostValue { return HostValue{Kind: HostValNull} }

// HostBool returns a boolean HostValue.
func HostBool(b bool) HostValue { return HostValue{Kind: HostValBool, Bool: b} }

// HostNumber returns a numeric HostValue.
func HostNumber(n float64) HostValue { return HostValue{Kind: HostValNumber, Num: n} }

// HostStringVal returns a string HostValue.
func HostStringVal(s string) HostValue {
	return HostValue{Kind: HostValString, Str: NewHostString(s)}
}

// DataKind discriminates the variants of plain structured Data (metadata, durable payloads).
type DataKind uint8

const (
	DataNull DataKind = iota
	DataBool
	DataNumber
	DataString
	DataArray
	DataObject
	DataFunctionMarker
)

// DataField pairs a HostString key with a Data value.
type DataField struct {
	Key HostString
	Val Data
}

// Data represents plain JSON-like structured data that may contain unpaired UTF-16 strings.
type Data struct {
	Kind   DataKind
	Bool   bool
	Num    float64
	Str    HostString
	Array  []Data
	Object []DataField
}

// ToHost converts a scalar Data value to its corresponding HostValue.
func (d Data) ToHost() HostValue {
	switch d.Kind {
	case DataNull:
		return HostNull()
	case DataBool:
		return HostBool(d.Bool)
	case DataNumber:
		return HostNumber(d.Num)
	case DataString:
		return HostValue{Kind: HostValString, Str: d.Str}
	case DataFunctionMarker:
		return HostValue{Kind: HostValFunctionMarker}
	default:
		return HostNull()
	}
}

// DataFromHost converts a scalar HostValue into Data.
func DataFromHost(v HostValue) Data {
	switch v.Kind {
	case HostValBool:
		return Data{Kind: DataBool, Bool: v.Bool}
	case HostValNumber:
		return Data{Kind: DataNumber, Num: v.Num}
	case HostValString:
		return Data{Kind: DataString, Str: v.Str}
	case HostValFunctionMarker:
		return Data{Kind: DataFunctionMarker}
	default:
		return Data{Kind: DataNull}
	}
}

// ToJSON converts shallow well-formed Data into a plain JSON-compatible Go value.
func (d Data) ToJSON() any {
	switch d.Kind {
	case DataNull:
		return nil
	case DataBool:
		return d.Bool
	case DataNumber:
		if math.IsNaN(d.Num) || math.IsInf(d.Num, 0) {
			return nil
		}
		return d.Num
	case DataString:
		return d.Str.String()
	case DataArray:
		out := make([]any, len(d.Array))
		for i, item := range d.Array {
			out[i] = item.ToJSON()
		}
		return out
	case DataObject:
		out := make(map[string]any, len(d.Object))
		for _, f := range d.Object {
			out[f.Key.String()] = f.Val.ToJSON()
		}
		return out
	default:
		return nil
	}
}

// DataFromJSON converts a decoded JSON value into Data.
func DataFromJSON(j any) Data {
	switch v := j.(type) {
	case nil:
		return Data{Kind: DataNull}
	case bool:
		return Data{Kind: DataBool, Bool: v}
	case float64:
		return Data{Kind: DataNumber, Num: v}
	case string:
		return Data{Kind: DataString, Str: NewHostString(v)}
	case []any:
		items := make([]Data, len(v))
		for i, item := range v {
			items[i] = DataFromJSON(item)
		}
		return Data{Kind: DataArray, Array: items}
	case map[string]any:
		fields := make([]DataField, 0, len(v))
		for k, val := range v {
			fields = append(fields, DataField{Key: NewHostString(k), Val: DataFromJSON(val)})
		}
		return Data{Kind: DataObject, Object: fields}
	default:
		return Data{Kind: DataNull}
	}
}

// CallKind classifies an in-flight host call for suspend/resume semantics.
type CallKind uint8

const (
	// CallBlocking cannot be suspended while in flight.
	CallBlocking CallKind = iota
	// CallIdempotent can be suspended and restarted with the same key on resume.
	CallIdempotent
	// CallDurable can be suspended once its durable payload has been recorded.
	CallDurable
)

// InFlight tracks an active host call.
type InFlight struct {
	Call           uint64
	Label          string
	Kind           CallKind
	HoldsFunctions bool
	Promise        ID
	Args           []HostValue
	Key            string
	// DurableData holds the recorded durable state; nil means not yet started/settled.
	DurableMu   sync.Mutex
	DurableData *Data
}

// Restart represents a suspended host call queued to restart upon resume.
type Restart struct {
	Call        uint64
	Label       string
	Kind        CallKind
	Promise     ID
	Args        []HostValue
	Key         string
	DurableData *Data
}

// SettlementKind discriminates host call settlement outcomes.
type SettlementKind uint8

const (
	SettlementUndefined SettlementKind = iota
	SettlementInterrupted
	SettlementFailure
	SettlementHost
	SettlementLost
)

// Settled holds the resolved or rejected HostValue of a completed host call.
type Settled struct {
	Label  string
	Owner  string
	OK     bool
	Result HostValue
}

// Settlement represents a completed host call waiting in the VM inbox.
type Settlement struct {
	Kind    SettlementKind
	Failure *HostFailure
	Host    *Settled
	LostMsg string
}

// FnEntry binds a registered host function in a VM's host table.
type FnEntry struct {
	Label    string
	Owner    string
	Fn       *HostFunction
	Durable  *DurableFunction
	Snapshot *SnapshotHooks
}

// GlobalBinding pairs a global variable name with its HostValue.
type GlobalBinding struct {
	Name  string
	Value HostValue
}

// Run holds per-run metadata and identifier shared with extensions and snapshots.
type Run struct {
	ID       string
	mu       sync.Mutex
	metadata Data
}

// UpdateMetadata runs fn under the run's metadata lock and returns its result.
func (r *Run) UpdateMetadata(fn func(m *Data)) {
	// Invoke callback while holding the metadata mutex.
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	fn(&r.metadata)
}

// SetMetadata replaces the run's metadata.
func (r *Run) SetMetadata(d Data) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.metadata = d
}

// Metadata returns a copy of the run's metadata.
func (r *Run) Metadata() Data {
	if r == nil {
		return Data{Kind: DataNull}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.metadata
}

// RunHost holds the host state attached to a VM instance.
type RunHost struct {
	Run        *Run
	Globals    []GlobalBinding
	Functions  []FnEntry
	Calls      []*InFlight
	Restarts   []Restart
	Restarted  []Restart // records restarted calls when no external executor is attached
	ScopeIDs   []string
	BootImage  *BootImage
	BootDigest string
	LocalFns   []any
	HostData   map[string]any
	OnRestart  func(vm *VM, r Restart)
}

// BareRunHost constructs a minimal RunHost with no host globals or extensions.
func BareRunHost() *RunHost {
	return &RunHost{
		Run:      &Run{},
		HostData: make(map[string]any),
	}
}
