// Package vmrt provides core value representations, host-boundary data
// types, heap objects, native execution frames, and VM state for Isojs.
package vmrt

import (
	"math"
	stdstrings "strings"

	pstr "github.com/aperturerobotics/isojs/strings"
)

// ID identifies a heap-allocated object or BigInt slot.
type ID = uint32

// MaxStringLen is the maximum permitted length of a runtime string in UTF-16 units.
const MaxStringLen = 1 << 24

// ValueTag discriminates runtime Value variants.
type ValueTag uint8

const (
	ValUndef ValueTag = iota
	ValUninit
	ValNull
	ValBool
	ValNum
	ValStr
	ValSym
	ValBig
	ValObj
)

// Value is an immutable, copyable runtime value.
type Value struct {
	Tag ValueTag
	B   bool
	Num float64
	ID  uint32
}

// Convenience constructors for Value variants.
func Undef() Value           { return Value{Tag: ValUndef} }
func Uninit() Value          { return Value{Tag: ValUninit} }
func Null() Value            { return Value{Tag: ValNull} }
func BoolVal(b bool) Value   { return Value{Tag: ValBool, B: b} }
func NumVal(n float64) Value { return Value{Tag: ValNum, Num: n} }
func StrVal(id pstr.StrID) Value {
	return Value{Tag: ValStr, ID: uint32(id)}
}
func SymVal(a pstr.Atom) Value { return Value{Tag: ValSym, ID: uint32(a)} }
func BigVal(id ID) Value       { return Value{Tag: ValBig, ID: id} }
func ObjVal(id ID) Value       { return Value{Tag: ValObj, ID: id} }

// IsNullish reports whether v is undefined, uninitialized, or null.
func (v Value) IsNullish() bool {
	return v.Tag == ValUndef || v.Tag == ValUninit || v.Tag == ValNull
}

// AsNum returns the numeric payload if v is a number.
func (v Value) AsNum() (float64, bool) {
	if v.Tag == ValNum {
		return v.Num, true
	}
	return 0, false
}

// AsObj returns the object ID if v is an object reference.
func (v Value) AsObj() (ID, bool) {
	if v.Tag == ValObj {
		return v.ID, true
	}
	return 0, false
}

// Slot wraps a Value stored on the VM stack.
type Slot struct {
	v Value
}

// PackSlot wraps a Value into a stack Slot.
func PackSlot(v Value) Slot { return Slot{v: v} }

// Get returns the unpacked Value stored in the slot.
func (s Slot) Get() Value { return s.v }

// Obj returns the object ID if the slot holds an object.
func (s Slot) Obj() (ID, bool) { return s.v.AsObj() }

// HostString represents a string crossing the host boundary, preserving
// unpaired UTF-16 surrogates when present.
type HostString struct {
	UTF8  string
	Units []uint16
}

// NewHostString constructs a HostString from valid UTF-8 text.
func NewHostString(s string) HostString {
	return HostString{UTF8: s}
}

// HostStringFromRunText decodes internal run text (which may be a carrier)
// into a HostString.
func HostStringFromRunText(runText string) HostString {
	if !pstr.HasMark(runText) {
		return HostString{UTF8: runText}
	}
	units := pstr.UnitsOf(runText)
	return HostString{
		UTF8:  pstr.HostText(runText),
		Units: units,
	}
}

// ToRunText encodes the HostString into canonical internal run text.
func (h HostString) ToRunText() string {
	if h.Units != nil {
		return pstr.FromUnits(h.Units)
	}
	return pstr.ExternalText(h.UTF8)
}

// DataTag discriminates host-boundary Data values.
type DataTag uint8

const (
	DataNull DataTag = iota
	DataBool
	DataNumber
	DataString
	DataArray
	DataObject
	DataFunctionMarker
)

// DataField is one ordered key/value pair in a DataObject.
type DataField struct {
	Key   HostString
	Value Data
}

// Data is a JSON-compatible value crossing the host boundary with preserved
// object key order.
type Data struct {
	Tag    DataTag
	Bool   bool
	Num    float64
	Int64  int64
	IsInt  bool
	Str    HostString
	Items  []Data
	Fields []DataField
}

// Data constructors.
func NullData() Data           { return Data{Tag: DataNull} }
func BoolData(b bool) Data     { return Data{Tag: DataBool, Bool: b} }
func FunctionMarkerData() Data { return Data{Tag: DataFunctionMarker} }
func StrData(s HostString) Data {
	return Data{Tag: DataString, Str: s}
}
func ArrayData(items []Data) Data {
	return Data{Tag: DataArray, Items: items}
}
func ObjectData(fields []DataField) Data {
	return Data{Tag: DataObject, Fields: fields}
}

// NumberData converts an f64 into a DataNumber (or DataNull for non-finite values).
func NumberData(n float64) Data {
	// Store exact integers as int64 when within safe int64 range.
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return NullData()
	}
	if math.Trunc(n) == n && math.Abs(n) < 9.2e18 {
		return Data{Tag: DataNumber, Num: n, Int64: int64(n), IsInt: true}
	}
	return Data{Tag: DataNumber, Num: n}
}

// AsFloat64 returns the numeric value of a DataNumber.
func (d Data) AsFloat64() float64 {
	if d.IsInt {
		return float64(d.Int64)
	}
	return d.Num
}

// Capability contract enums shared across runtime subsystems.
type (
	AsyncPhase         uint8
	CombKind           uint8
	FastMath           uint8
	GenState           uint8
	Items              uint8
	IterKind           uint8
	MapKey             uint8
	PromiseState       uint8
	Code               uint8
	Exit               uint8
	FrameKind          uint8
	Job                uint8
	Reaction           uint8
	Resume             uint8
	TranslateFunctions uint8
	TranslatePromises  uint8
)

// KindTag discriminates heap object representations.
type KindTag uint8

const (
	KindOrdinary KindTag = iota
	KindArray
	KindSet
	KindMap
	KindError
	KindPromise
	KindClosure
	KindNative
	KindBound
	KindNamespace
	KindArguments
	KindHostItems
	KindHeaders
	KindArrayIter
	KindMapIter
	KindStrIter
	KindListIter
	KindGenerator
	KindIterHelper
	KindExoticIter
)

// Object flags.
const (
	FlagAccessors uint32 = 1 << 0
	FlagSparse    uint32 = 1 << 1
)

// Property flags.
const (
	PropEnumerable uint8 = 1 << 0
	PropAccessor   uint8 = 1 << 1
)

// MapEntry stores a key/value pair in a Map or Set object.
type MapEntry struct {
	Key   Value
	Value Value
}

// NativeFn is a host-provided or built-in callable invoked by the VM.
type NativeFn func(vm *VM, this Value, args []Value) (Value, *Value)

// Property stores one own property on an Obj.
type Property struct {
	Key    pstr.Atom
	Value  Value
	Getter Value
	Setter Value
	Flags  uint8
}

// Obj is a heap-allocated JavaScript object.
type Obj struct {
	Kind      KindTag
	Proto     ID
	HasProto  bool
	Flags     uint32
	ClassName string
	JSONStamp uint32

	Props   []Property
	Items   []Value
	Entries []MapEntry
	Fn      NativeFn
	Inspect string

	// Optional promise and generator metadata.
	PromiseSt     PromiseState
	PromiseResult Value
	GenSt         GenState
	GenNextFn     func(vm *VM, mode int, sent Value) (Value, bool, *Value)
}

// IsCallable reports whether the object can be called as a function.
func (o *Obj) IsCallable() bool {
	return o.Kind == KindClosure || o.Kind == KindNative || o.Kind == KindBound
}

// SymbolText formats a well-known symbol atom for console output.
func SymbolText(a pstr.Atom) string {
	switch a {
	case pstr.SymIterator:
		return "Symbol(Symbol.iterator)"
	case pstr.SymAsyncIterator:
		return "Symbol(Symbol.asyncIterator)"
	case pstr.SymToPrimitive:
		return "Symbol(Symbol.toPrimitive)"
	case pstr.SymToStringTag:
		return "Symbol(Symbol.toStringTag)"
	default:
		return "Symbol()"
	}
}

// FormatThrown formats a thrown VM value into a Go error string for diagnostics.
func FormatThrown(vm *VM, v Value) string {
	if v.Tag == ValStr {
		return vm.Text(v.ID)
	}
	if v.Tag == ValObj {
		var b stdstrings.Builder
		name := vm.Peek(v.ID, vm.Names.Name)
		msg := vm.Peek(v.ID, vm.Names.Message)
		ns := "Error"
		if name.Tag != ValUndef {
			ns = vm.QuietString(name)
		}
		ms := ""
		if msg.Tag != ValUndef {
			ms = vm.QuietString(msg)
		}
		if ms == "" {
			return ns
		}
		b.WriteString(ns)
		b.WriteString(": ")
		b.WriteString(ms)
		return b.String()
	}
	return vm.QuietString(v)
}
