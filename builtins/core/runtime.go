// Package core implements the core built-in prototypes, constructors,
// lazy module loading, value coercions, diagnostics, and accessor dispatch.
package core

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	psstrings "github.com/aperturerobotics/isojs/strings"
)

// ID identifies an allocated object on the VM heap.
type ID uint32

// Atom identifies an interned property key or identifier string.
type Atom uint32

// StrID identifies an interned runtime string value.
type StrID uint32

// Property attribute flags stored on object property descriptors.
const (
	FlagWritable     uint8 = 1 << 0
	FlagEnumerable   uint8 = 1 << 1
	FlagConfigurable uint8 = 1 << 2

	DefaultFlags uint8 = FlagWritable | FlagEnumerable | FlagConfigurable
	FixedFlags   uint8 = 0
	HiddenFlags  uint8 = FlagWritable | FlagConfigurable

	// NotCallback marks native functions that callback sites reject.
	NotCallback uint32 = 1 << 0

	// MaxStringLen caps constructed string lengths during coercion.
	MaxStringLen = 1 << 28

	// ThrewPC is the handler PC sentinel used when native conversions catch throws.
	ThrewPC uint32 = math.MaxUint32
)

// ValueKind discriminates runtime JS values.
type ValueKind uint8

const (
	KindUndef ValueKind = iota
	KindUninit
	KindNull
	KindBool
	KindNum
	KindStr
	KindSymbol
	KindBigInt
	KindObj
)

// Value represents a dynamically typed runtime value.
type Value struct {
	Kind   ValueKind
	Bool   bool
	Num    float64
	Str    StrID
	Symbol uint32
	BigInt string
	ObjID  ID
}

// UndefValue returns the undefined value.
func UndefValue() Value { return Value{Kind: KindUndef} }

// UninitValue returns the uninitialized sentinel value used for accessor slots.
func UninitValue() Value { return Value{Kind: KindUninit} }

// NullValue returns the null value.
func NullValue() Value { return Value{Kind: KindNull} }

// BoolValue returns a boolean value.
func BoolValue(b bool) Value { return Value{Kind: KindBool, Bool: b} }

// NumValue returns a numeric value.
func NumValue(n float64) Value { return Value{Kind: KindNum, Num: n} }

// StrValue returns a string value referencing an interned string ID.
func StrValue(s StrID) Value { return Value{Kind: KindStr, Str: s} }

// SymbolValue returns a symbol value.
func SymbolValue(id uint32) Value { return Value{Kind: KindSymbol, Symbol: id} }

// BigIntValue returns a BigInt value.
func BigIntValue(text string) Value { return Value{Kind: KindBigInt, BigInt: text} }

// ObjValue returns an object reference value.
func ObjValue(id ID) Value { return Value{Kind: KindObj, ObjID: id} }

// AsObj extracts the object ID when the value is an object.
func (v Value) AsObj() (ID, bool) {
	if v.Kind == KindObj {
		return v.ObjID, true
	}
	return 0, false
}

// ThrownError wraps a runtime-thrown Value as a Go error.
type ThrownError struct {
	Value Value
}

func (e *ThrownError) Error() string {
	return fmt.Sprintf("runtime exception: %v", e.Value)
}

// FastMath identifies native math functions eligible for fast-path dispatch.
type FastMath uint8

const (
	FastMathNone FastMath = iota
)

// NativeFunc is the signature for native built-in functions.
type NativeFunc func(vm *VM, this Value, args []Value, callee ID) (Value, error)

// NativeInfo holds metadata for a native function object.
type NativeInfo struct {
	Fn     NativeFunc
	Data   Value
	Name   Atom
	Length uint8
	Ctor   bool
	Fast   FastMath
}

// BytesData holds backing storage and view metadata for ArrayBuffer, DataView,
// TypedArray, and Buffer objects.
type BytesData struct {
	Elem   Elem
	Buffer bool
	Data   []byte
	Offset int
	Length int
}

// ToSlice returns the active byte slice for this buffer or view.
func (b *BytesData) ToSlice(_ *VM) []byte {
	// Clamp offset and length to the backing slice bounds.
	if b == nil {
		return nil
	}
	end := b.Offset + b.Length
	if b.Length == 0 && b.Offset == 0 {
		return b.Data
	}
	if b.Offset < 0 || b.Length < 0 || b.Offset > len(b.Data) {
		return nil
	}
	if end > len(b.Data) {
		end = len(b.Data)
	}
	return b.Data[b.Offset:end]
}

// ObjKind discriminates heap object representations.
type ObjKind uint8

const (
	ObjOrdinary ObjKind = iota
	ObjArray
	ObjNative
	ObjClosure
	ObjBound
	ObjDate
	ObjRegExp
	ObjBytes
	ObjError
	ObjNamespace
	ObjPromise
	ObjGenerator
	ObjArrayIter
	ObjMapIter
	ObjStrIter
	ObjListIter
	ObjURL
	ObjSearchParams
)

// PropEntry stores a single own property on an object.
type PropEntry struct {
	Key   Atom
	Value Value
	Flags uint8
}

// Props stores an object's own properties in insertion order with O(1) lookup.
type Props struct {
	entries []PropEntry
	index   map[Atom]int
}

// Insert sets or updates a property with the given flags.
func (p *Props) Insert(key Atom, val Value, flags uint8) {
	if p.index != nil {
		if idx, ok := p.index[key]; ok {
			p.entries[idx].Value = val
			p.entries[idx].Flags = flags
			return
		}
	}
	p.PushNew(key, val, flags)
}

// PushNew appends a property known not to exist yet.
func (p *Props) PushNew(key Atom, val Value, flags uint8) {
	if p.index == nil {
		p.index = make(map[Atom]int)
	}
	p.index[key] = len(p.entries)
	p.entries = append(p.entries, PropEntry{Key: key, Value: val, Flags: flags})
}

// Get returns the value of an own property if present.
func (p *Props) Get(key Atom) (Value, bool) {
	// Look up key in the index map when initialized.
	if p.index == nil {
		return UndefValue(), false
	}
	idx, ok := p.index[key]
	if !ok {
		return UndefValue(), false
	}
	return p.entries[idx].Value, true
}

// GetEntry returns the full property entry if present.
func (p *Props) GetEntry(key Atom) (PropEntry, bool) {
	// Look up the full descriptor entry when initialized.
	if p.index == nil {
		return PropEntry{}, false
	}
	idx, ok := p.index[key]
	if !ok {
		return PropEntry{}, false
	}
	return p.entries[idx], true
}

// Clone returns a deep copy of the property table.
func (p *Props) Clone() Props {
	if len(p.entries) == 0 {
		return Props{}
	}
	entries := make([]PropEntry, len(p.entries))
	copy(entries, p.entries)
	index := make(map[Atom]int, len(p.index))
	for k, v := range p.index {
		index[k] = v
	}
	return Props{entries: entries, index: index}
}

// Obj represents a heap-allocated object.
type Obj struct {
	Proto     *ID
	Kind      ObjKind
	Flags     uint32
	Props     Props
	Elements  []Value
	Native    *NativeInfo
	DateMs    float64
	Bytes     *BytesData
	ListItems []Value
	IterPos   int
	RegExpSrc string
	RegExpFlg string
	URLText   string
	ParamsTxt string
}

// NewObj constructs a heap object with the given prototype and kind.
func NewObj(proto *ID, kind ObjKind) Obj {
	return Obj{Proto: proto, Kind: kind}
}

// IsCallable reports whether this object can be invoked as a function.
func (o *Obj) IsCallable() bool {
	return o.Kind == ObjNative || o.Kind == ObjClosure || o.Kind == ObjBound
}

// Clone returns a deep copy of the object.
func (o *Obj) Clone() Obj {
	cp := *o
	if o.Proto != nil {
		p := *o.Proto
		cp.Proto = &p
	}
	cp.Props = o.Props.Clone()
	if o.Elements != nil {
		cp.Elements = append([]Value(nil), o.Elements...)
	}
	if o.Native != nil {
		n := *o.Native
		cp.Native = &n
	}
	if o.Bytes != nil {
		b := *o.Bytes
		if o.Bytes.Data != nil {
			b.Data = append([]byte(nil), o.Bytes.Data...)
		}
		cp.Bytes = &b
	}
	if o.ListItems != nil {
		cp.ListItems = append([]Value(nil), o.ListItems...)
	}
	return cp
}

// Strings interns runtime strings and atoms in append-only order.
type Strings struct {
	texts  []string
	byText map[string]Atom
	bufs   int
}

// NewStrings creates an empty string interner.
func NewStrings() Strings {
	return Strings{
		byText: make(map[string]Atom),
		bufs:   1,
	}
}

// Intern interns s and returns its Atom ID.
func (s *Strings) Intern(text string) Atom {
	if s.byText == nil {
		s.byText = make(map[string]Atom)
		s.bufs = 1
	}
	if id, ok := s.byText[text]; ok {
		return id
	}
	id := Atom(len(s.texts))
	s.texts = append(s.texts, text)
	s.byText[text] = id
	return id
}

// InternStatic interns a static string literal and returns its Atom ID.
func (s *Strings) InternStatic(text string) Atom {
	return s.Intern(text)
}

// InternStr interns a string and returns it as a StrID.
func (s *Strings) InternStr(text string) StrID {
	return StrID(s.Intern(text))
}

// Lookup returns the Atom for text if already interned.
func (s *Strings) Lookup(text string) (Atom, bool) {
	if s.byText == nil {
		return 0, false
	}
	id, ok := s.byText[text]
	return id, ok
}

// Text returns the string for an Atom.
func (s *Strings) Text(a Atom) string {
	if int(a) >= len(s.texts) {
		return ""
	}
	return s.texts[a]
}

// StrText returns the string for a StrID.
func (s *Strings) StrText(id StrID) string {
	return s.Text(Atom(id))
}

// Counts returns the internal buffer count and total interned string count.
func (s *Strings) Counts() (bufs int, count int) {
	return s.bufs, len(s.texts)
}

// Clone returns a deep copy of the interner.
func (s *Strings) Clone() Strings {
	texts := append([]string(nil), s.texts...)
	byText := make(map[string]Atom, len(s.byText))
	for k, v := range s.byText {
		byText[k] = v
	}
	return Strings{texts: texts, byText: byText, bufs: s.bufs}
}

// Heap stores all allocated runtime objects.
type Heap struct {
	objs []Obj
}

// NewHeap creates a heap with the given initial capacity.
func NewHeap(capacity int) Heap {
	return Heap{objs: make([]Obj, 0, capacity)}
}

// Len returns the number of allocated objects.
func (h *Heap) Len() int { return len(h.objs) }

// Alloc stores an object on the heap and returns its ID.
func (h *Heap) Alloc(o Obj) ID {
	id := ID(len(h.objs))
	h.objs = append(h.objs, o)
	return id
}

// Get returns a pointer to the heap object with the given ID.
func (h *Heap) Get(id ID) *Obj {
	return &h.objs[id]
}

// MarkContained notifies the collector that v is referenced by a heap object.
func (h *Heap) MarkContained(_ Value) {}

// Clone returns a deep copy of the heap.
func (h *Heap) Clone() Heap {
	objs := make([]Obj, len(h.objs))
	for i := range h.objs {
		objs[i] = h.objs[i].Clone()
	}
	return Heap{objs: objs}
}

// Realm stores the well-known prototype IDs and standard library prototypes.
type Realm struct {
	ObjectProto            ID
	FunctionProto          ID
	ArrayProto             ID
	StringProto            ID
	NumberProto            ID
	BooleanProto           ID
	SymbolProto            ID
	ErrorProto             ID
	TypeErrorProto         ID
	RangeErrorProto        ID
	SyntaxErrorProto       ID
	ReferenceErrorProto    ID
	AggregateErrorProto    ID
	PromiseProto           ID
	MapProto               ID
	SetProto               ID
	IterProto              ID
	GeneratorProto         ID
	GeneratorFunctionProto ID
	ArgumentsValues        ID
	Std                    StdProtos
}

// Names caches frequently accessed interned property atoms.
type Names struct {
	Length      Atom
	Buffer      Atom
	Prototype   Atom
	Constructor Atom
	Value       Atom
	Done        Atom
	Name        Atom
	Message     Atom
	Description Atom
}

// InitNames interns all standard cached names into atoms.
func InitNames(atoms *Strings) Names {
	return Names{
		Length:      atoms.InternStatic("length"),
		Buffer:      atoms.InternStatic("buffer"),
		Prototype:   atoms.InternStatic("prototype"),
		Constructor: atoms.InternStatic("constructor"),
		Value:       atoms.InternStatic("value"),
		Done:        atoms.InternStatic("done"),
		Name:        atoms.InternStatic("name"),
		Message:     atoms.InternStatic("message"),
		Description: atoms.InternStatic("description"),
	}
}

// Program describes a compiled program's global references for lazy setup.
type Program struct {
	Globals          []Atom
	NamesConstructor bool
}

// Hint guides primitive conversion for ConvertCatching.
type Hint uint8

const (
	HintDefault Hint = iota
	HintNumber
	HintString
)

// Step represents the outcome of a frame conversion step.
type Step struct {
	Done  bool
	Value Value
}

// Frame provides the native frame interface used by ConvertCatching.
type Frame interface {
	Base() int
	Convert(vm *VM, v Value, hint Hint) (Step, error)
}

// Handler records an exception handler frame on the VM.
type Handler struct {
	PC uint32
	SP uint32
}

// VM holds the runtime state required by built-in setup and operations.
type VM struct {
	Atoms         Strings
	Heap          Heap
	Realm         Realm
	Names         Names
	GlobalMap     map[Atom]Value
	CharStrs      []StrID
	Stack         []Value
	Handlers      []Handler
	RestrictedHit bool
	Fatal         error

	// Metering hooks for budget_point.
	HeapMeter   func(delta int)
	ReplayMeter func(delta int)
	TimeChecker func() error

	// Optional override hooks for VM operations.
	OnDensify        func(vm *VM, id ID) error
	OnGetCalling     func(vm *VM, id ID, key Atom) (Value, error)
	OnSetupAsyncIter func(vm *VM)
	OnMakingBuiltins func(vm *VM, fn func(*VM))
	OnSymbolAccessor func(vm *VM, this ID, key Atom) bool
	OnStringOf       func(vm *VM, v Value) (StrID, error)
	OnNumberOf       func(vm *VM, v Value) (float64, error)
	Hooks            ModuleHooks
}

// NewScratchVM creates an uninitialized VM ready for Setup.
func NewScratchVM() *VM {
	atoms := NewStrings()
	names := InitNames(&atoms)
	return &VM{
		Atoms:     atoms,
		Heap:      NewHeap(0),
		Names:     names,
		GlobalMap: make(map[Atom]Value),
		Hooks:     DefaultModuleHooks(),
	}
}

// Alloc allocates an object on the VM heap and returns its ID.
func (vm *VM) Alloc(o Obj) ID {
	return vm.Heap.Alloc(o)
}

// NewObject allocates a plain object inheriting from Object.prototype.
func (vm *VM) NewObject() ID {
	proto := vm.Realm.ObjectProto
	return vm.Alloc(NewObj(&proto, ObjOrdinary))
}

// DefineHidden inserts a non-enumerable, writable, configurable property.
func (vm *VM) DefineHidden(target ID, key Atom, v Value) {
	vm.Heap.MarkContained(v)
	vm.Heap.Get(target).Props.Insert(key, v, HiddenFlags)
}

// GetObj walks the prototype chain to read a data property without invoking getters.
func (vm *VM) GetObj(id ID, key Atom) Value {
	cur := &id
	for cur != nil {
		obj := vm.Heap.Get(*cur)
		if v, ok := obj.Props.Get(key); ok {
			return v
		}
		cur = obj.Proto
	}
	return UndefValue()
}

// GetCalling reads a property from an object, delegating to OnGetCalling if set.
func (vm *VM) GetCalling(id ID, key Atom) (Value, error) {
	if vm.OnGetCalling != nil {
		return vm.OnGetCalling(vm, id, key)
	}
	return vm.GetObj(id, key), nil
}

// Text returns the text for a StrID.
func (vm *VM) Text(s StrID) string {
	return vm.Atoms.StrText(s)
}

// Densify ensures an array's backing storage is dense before iteration.
func (vm *VM) Densify(id ID) error {
	if vm.OnDensify != nil {
		return vm.OnDensify(vm, id)
	}
	return nil
}

// MakingBuiltins runs fn in built-in construction mode.
func (vm *VM) MakingBuiltins(fn func(*VM)) {
	if vm.OnMakingBuiltins != nil {
		vm.OnMakingBuiltins(vm, fn)
		return
	}
	fn(vm)
}

// CheckTime checks whether the execution time budget has been exceeded.
func (vm *VM) CheckTime() error {
	if vm.TimeChecker != nil {
		return vm.TimeChecker()
	}
	return nil
}

// HeapPoint reports a heap metering checkpoint.
func (vm *VM) HeapPoint(delta int) {
	if vm.HeapMeter != nil {
		vm.HeapMeter(delta)
	}
}

// SetupAsyncIteration runs async-iteration setup hooks.
func (vm *VM) SetupAsyncIteration() {
	if vm.OnSetupAsyncIter != nil {
		vm.OnSetupAsyncIter(vm)
	}
}

// SymbolAccessor reports whether (this, key) targets Symbol.prototype.description.
func (vm *VM) SymbolAccessor(this ID, key Atom) bool {
	if vm.OnSymbolAccessor != nil {
		return vm.OnSymbolAccessor(vm, this, key)
	}
	if key != vm.Names.Description {
		return false
	}
	cur := &this
	for cur != nil {
		if *cur == vm.Realm.SymbolProto {
			return true
		}
		cur = vm.Heap.Get(*cur).Proto
	}
	return false
}

// TypeOf returns the JS typeof string for v.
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
	case KindSymbol:
		return "symbol"
	case KindBigInt:
		return "bigint"
	case KindObj:
		if vm.Heap.Get(v.ObjID).IsCallable() {
			return "function"
		}
		return "object"
	default:
		return "undefined"
	}
}

// StringOf converts a primitive value to an interned StrID.
func (vm *VM) StringOf(v Value) (StrID, error) {
	if vm.OnStringOf != nil {
		return vm.OnStringOf(vm, v)
	}
	switch v.Kind {
	case KindUndef, KindUninit:
		return vm.Atoms.InternStr("undefined"), nil
	case KindNull:
		return vm.Atoms.InternStr("null"), nil
	case KindBool:
		if v.Bool {
			return vm.Atoms.InternStr("true"), nil
		}
		return vm.Atoms.InternStr("false"), nil
	case KindNum:
		return vm.Atoms.InternStr(formatJSNumber(v.Num)), nil
	case KindStr:
		return v.Str, nil
	case KindBigInt:
		return vm.Atoms.InternStr(v.BigInt), nil
	case KindSymbol:
		return 0, &ThrownError{Value: vm.TypeError("Cannot convert a Symbol value to a string")}
	default:
		return vm.Atoms.InternStr("[object Object]"), nil
	}
}

// NumberOf converts a primitive value to a float64 following JS ToNumber rules.
func (vm *VM) NumberOf(v Value) (float64, error) {
	if vm.OnNumberOf != nil {
		return vm.OnNumberOf(vm, v)
	}
	switch v.Kind {
	case KindUndef, KindUninit:
		return math.NaN(), nil
	case KindNull:
		return 0, nil
	case KindBool:
		if v.Bool {
			return 1, nil
		}
		return 0, nil
	case KindNum:
		return v.Num, nil
	case KindStr:
		return StrToNum(vm.Text(v.Str)), nil
	case KindSymbol:
		return 0, &ThrownError{Value: vm.TypeError("Cannot convert a Symbol value to a number")}
	case KindBigInt:
		return 0, &ThrownError{Value: vm.TypeError("Cannot convert a BigInt value to a number")}
	default:
		return math.NaN(), nil
	}
}

// TypeError allocates a TypeError object with the given message.
func (vm *VM) TypeError(msg string) Value {
	return vm.newError(vm.Realm.TypeErrorProto, "TypeError", msg)
}

// RangeError allocates a RangeError object with the given message.
func (vm *VM) RangeError(msg string) Value {
	return vm.newError(vm.Realm.RangeErrorProto, "RangeError", msg)
}

func (vm *VM) newError(proto ID, name, msg string) Value {
	var p *ID
	if vm.Heap.Len() > int(proto) {
		p = &proto
	}
	id := vm.Alloc(NewObj(p, ObjError))
	obj := vm.Heap.Get(id)
	obj.Props.Insert(vm.Names.Name, StrValue(vm.Atoms.InternStr(name)), HiddenFlags)
	obj.Props.Insert(vm.Names.Message, StrValue(vm.Atoms.InternStr(msg)), HiddenFlags)
	return ObjValue(id)
}

func formatJSNumber(n float64) string {
	switch {
	case math.IsNaN(n):
		return "NaN"
	case math.IsInf(n, 1):
		return "Infinity"
	case math.IsInf(n, -1):
		return "-Infinity"
	case n == 0:
		return "0"
	}
	// JS uses plain decimal notation for magnitudes in [1e-6, 1e21) and exponent form otherwise.
	magnitude := math.Abs(n)
	if magnitude >= jsMinDecimal && magnitude < jsMaxDecimal {
		return strconv.FormatFloat(n, 'f', -1, 64)
	}
	text := strconv.FormatFloat(n, 'e', -1, 64)
	mantissa, exponent, _ := strings.Cut(text, "e")
	sign := exponent[:1]
	digits := strings.TrimLeft(exponent[1:], "0")
	return mantissa + "e" + sign + digits
}

// Decimal-notation bounds used by JS Number::toString.
const (
	jsMinDecimal = 1e-6
	jsMaxDecimal = 1e21
)

// ExternalText normalizes a string for external presentation by replacing
// invalid UTF-8 sequences with U+FFFD and escaping carrier mark runes.
func ExternalText(s string) string {
	return psstrings.ExternalText(strings.ToValidUTF8(s, "\uFFFD"))
}
