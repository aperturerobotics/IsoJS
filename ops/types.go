// Package ops implements property access, type conversions, operators and
// iteration over program values.
//
// The package owns a compact object model: a [VM] holds a [Heap] of [Obj]
// records, a [Strings] interner for property names and string contents, and a
// [Realm] of built-in prototypes. Behaviour that lives outside this package
// (running program closures, generators, accessor builtins, exotic objects)
// is reached through [VMHooks].
package ops

import (
	"fmt"
	"math"
	"math/big"
	"unicode/utf8"

	"github.com/aperturerobotics/isojs/value"
)

// ---------- limits and protocol constants ----------

const (
	// MaxStringLen is the longest string, in bytes, an operation may build.
	MaxStringLen = 1 << 24
	// MaxArrayLen is the largest length a dense or sparse array may take.
	MaxArrayLen = 10_000_000
	// MaxArrayIndex bounds array indexes: 2^32-1 and above are plain keys.
	MaxArrayIndex = math.MaxUint32
	// ElementBytes is the heap accounting charge for one array element.
	ElementBytes = 16
	// ASCIICacheLen is the number of single-character ASCII strings the VM caches.
	ASCIICacheLen = 128
	// NativeFuel is the fuel charged for calling a native function where a
	// program call would have charged its own steps.
	NativeFuel = 1
)

// Iteration contexts passed to [VM.GetIteratorIn] and [VM.NotIterable];
// they select the wording of a "not iterable" error.
const (
	IterForOf uint8 = iota
	IterSpread
	IterDestructure
	IterDelegate
	IterForAwait
)

// Iterator requests: which method of a delegated iterator a step calls.
const (
	ReqNext uint8 = iota
	ReqThrow
	ReqReturn
)

// Ways an async-from-sync adapter drives its synchronous iterator.
const (
	// ByClose closes the synchronous iterator after an abrupt step.
	ByClose uint8 = iota
	// ByCounted calls the step as a fuel-counted call.
	ByCounted
	// ByResume resumes a suspended generator directly.
	ByResume
	// ByUncounted calls the step without charging fuel.
	ByUncounted
)

// Sentinels for "no object", "no atom" and "no string".
const (
	NoID   ID    = 0
	NoAtom Atom  = 0
	NoStr  StrID = 0
)

// ---------- identifiers ----------

// ID names an object in the [Heap]; [NoID] is never a live object.
type ID uint32

// Atom names an interned property key. Atoms up to [SymLast] are the
// well-known symbols; larger atoms are interned strings.
type Atom uint32

// StrID names a string held by the [Strings] table.
type StrID uint32

// Well-known symbols, reserved at the bottom of the atom space.
const (
	SymIterator Atom = iota + 1
	SymAsyncIterator
	SymToPrimitive
	SymToStringTag
	// SymLast is the largest atom reserved for symbols.
	SymLast Atom = 64
)

// symbolText is how a well-known symbol prints as a key.
func symbolText(s Atom) string {
	switch s {
	case SymIterator:
		return "Symbol(Symbol.iterator)"
	case SymAsyncIterator:
		return "Symbol(Symbol.asyncIterator)"
	case SymToPrimitive:
		return "Symbol(Symbol.toPrimitive)"
	default:
		return "Symbol(Symbol.toStringTag)"
	}
}

// symbolDescription is a well-known symbol's description.
func symbolDescription(s Atom) string {
	switch s {
	case SymIterator:
		return "Symbol.iterator"
	case SymAsyncIterator:
		return "Symbol.asyncIterator"
	case SymToPrimitive:
		return "Symbol.toPrimitive"
	case SymToStringTag:
		return "Symbol.toStringTag"
	default:
		return ""
	}
}

// ---------- values ----------

// Tag discriminates the variants of a [Value].
type Tag uint8

// Value tags.
const (
	TagUndef Tag = iota
	TagNull
	TagBool
	TagNum
	TagStr
	TagObj
	TagSym
	TagBig
	// TagUninit marks an array hole or an accessor not yet materialised.
	TagUninit
)

// Value is a program value. Only the field selected by Tag is meaningful:
// Bool, Num, Str (strings), ID (objects and BigInts) or Sym (symbols).
type Value struct {
	Tag  Tag
	Bool bool
	Num  float64
	Str  StrID
	ID   ID
	Sym  Atom
}

// UndefVal returns undefined.
func UndefVal() Value { return Value{Tag: TagUndef} }

// NullVal returns null.
func NullVal() Value { return Value{Tag: TagNull} }

// BoolVal returns a boolean.
func BoolVal(b bool) Value { return Value{Tag: TagBool, Bool: b} }

// NumVal returns a number.
func NumVal(n float64) Value { return Value{Tag: TagNum, Num: n} }

// StrVal returns the string with the given id.
func StrVal(s StrID) Value { return Value{Tag: TagStr, Str: s} }

// ObjVal returns a reference to the object id.
func ObjVal(id ID) Value { return Value{Tag: TagObj, ID: id} }

// SymVal returns the symbol named by atom s.
func SymVal(s Atom) Value { return Value{Tag: TagSym, Sym: s} }

// BigVal returns the BigInt stored under id in [Heap.BigInts].
func BigVal(id ID) Value { return Value{Tag: TagBig, ID: id} }

// UninitVal returns the hole marker.
func UninitVal() Value { return Value{Tag: TagUninit} }

// IsNullish reports whether v is undefined, null or a hole.
func (v Value) IsNullish() bool {
	return v.Tag == TagUndef || v.Tag == TagNull || v.Tag == TagUninit
}

// AsObj returns the object v refers to.
func (v Value) AsObj() (ID, bool) { return v.ID, v.Tag == TagObj }

// String renders v for debugging.
func (v Value) String() string {
	switch v.Tag {
	case TagUndef:
		return "undefined"
	case TagNull:
		return "null"
	case TagBool:
		return fmt.Sprint(v.Bool)
	case TagNum:
		return value.NumToString(v.Num)
	case TagStr:
		return fmt.Sprintf("str#%d", v.Str)
	case TagObj:
		return fmt.Sprintf("obj#%d", v.ID)
	case TagSym:
		return fmt.Sprintf("sym#%d", v.Sym)
	case TagBig:
		return fmt.Sprintf("big#%d", v.ID)
	default:
		return "<hole>"
	}
}

// ---------- strings ----------

// Strings interns property keys and stores string contents. Every atom owns
// one string; strings made at run time need not be atoms.
type Strings struct {
	texts   []string
	atomStr []StrID
	index   []int64
	byText  map[string]Atom
}

// NewStrings returns an interner with the well-known symbols reserved.
func NewStrings() *Strings {
	s := &Strings{
		texts:  []string{""},
		byText: make(map[string]Atom),
	}
	for a := Atom(0); a <= SymLast; a++ {
		s.atomStr = append(s.atomStr, s.AllocStr(symbolDescription(a)))
		s.index = append(s.index, -1)
	}
	return s
}

// Intern returns the atom for text, creating it on first use.
func (s *Strings) Intern(text string) Atom {
	// Reuse an existing atom, otherwise store the text and cache its array index.
	if a, ok := s.byText[text]; ok {
		return a
	}
	a := Atom(len(s.atomStr))
	s.atomStr = append(s.atomStr, s.AllocStr(text))
	idx := int64(-1)
	if i, ok := value.IndexOfKey(text); ok {
		idx = int64(i)
	}
	s.index = append(s.index, idx)
	s.byText[text] = a
	return a
}

// InternID returns the atom for the contents of string id.
func (s *Strings) InternID(id StrID) Atom { return s.Intern(s.Get(id)) }

// Lookup returns the atom for text without creating one.
func (s *Strings) Lookup(text string) (Atom, bool) {
	a, ok := s.byText[text]
	return a, ok
}

// AllocStr stores text as a new, uninterned string.
func (s *Strings) AllocStr(text string) StrID {
	s.texts = append(s.texts, text)
	return StrID(len(s.texts) - 1)
}

// Get returns the contents of string id.
func (s *Strings) Get(id StrID) string {
	if int(id) >= len(s.texts) {
		return ""
	}
	return s.texts[id]
}

// AtomStr returns the string owned by atom a.
func (s *Strings) AtomStr(a Atom) StrID {
	if int(a) >= len(s.atomStr) {
		return NoStr
	}
	return s.atomStr[a]
}

// Text returns the text of atom a.
func (s *Strings) Text(a Atom) string { return s.Get(s.AtomStr(a)) }

// Index returns the array index atom a spells, if it is a canonical one.
func (s *Strings) Index(a Atom) (uint32, bool) {
	if int(a) >= len(s.index) || s.index[a] < 0 {
		return 0, false
	}
	return uint32(s.index[a]), true
}

// ---------- realm ----------

// Names caches the atoms of keys the operations consult by name.
type Names struct {
	Constructor Atom
	Done        Atom
	Length      Atom
	Message     Atom
	Name        Atom
	Next        Atom
	Prototype   Atom
	Return      Atom
	Size        Atom
	Stack       Atom
	Throw       Atom
	ToString    Atom
	Value       Atom
	ValueOf     Atom
}

func newNames(s *Strings) Names {
	return Names{
		Constructor: s.Intern("constructor"),
		Done:        s.Intern("done"),
		Length:      s.Intern("length"),
		Message:     s.Intern("message"),
		Name:        s.Intern("name"),
		Next:        s.Intern("next"),
		Prototype:   s.Intern("prototype"),
		Return:      s.Intern("return"),
		Size:        s.Intern("size"),
		Stack:       s.Intern("stack"),
		Throw:       s.Intern("throw"),
		ToString:    s.Intern("toString"),
		Value:       s.Intern("value"),
		ValueOf:     s.Intern("valueOf"),
	}
}

// Realm holds the built-in prototypes the operations fall back on.
type Realm struct {
	ObjectProto         ID
	FunctionProto       ID
	ArrayProto          ID
	StringProto         ID
	NumberProto         ID
	BooleanProto        ID
	SymbolProto         ID
	BigIntProto         ID
	ErrorProto          ID
	PromiseProto        ID
	MapProto            ID
	SetProto            ID
	IterProto           ID
	GeneratorProto      ID
	AsyncGeneratorProto ID
	AsyncFromSyncProto  ID
	URLProto            ID
	// BigIntLoaded records that a BigInt's property has been read, so the
	// BigInt prototype is in use.
	BigIntLoaded bool
}

// ---------- objects ----------

// ObjKindTag says what sort of object an [Obj] is.
type ObjKindTag uint8

// Object kinds.
const (
	KindOrdinary ObjKindTag = iota
	KindArray
	KindArguments
	KindClosure
	KindNative
	KindBound
	KindAccessorPair
	KindError
	KindDate
	KindBytes
	KindMap
	KindSet
	KindPromise
	KindGenerator
	KindAsyncGenerator
	KindIterHelper
	KindArrayIter
	KindMapIter
	KindStrIter
	KindListIter
	KindExoticIter
	KindAsyncFromSync
	KindNamespace
	KindHostItems
	KindExotic
	KindBigInt
)

// ObjFlags are per-object state bits.
type ObjFlags = uint8

// Object flags.
const (
	// ObjSparse marks an array whose far elements live in its properties.
	ObjSparse ObjFlags = 1 << iota
	// ObjNonExtensible forbids adding properties.
	ObjNonExtensible
	// ObjSealed forbids adding or deleting properties.
	ObjSealed
	// ObjFrozen forbids any property change.
	ObjFrozen
	// ObjAccessors marks an object that holds accessor properties.
	ObjAccessors
	// ObjNameDeleted marks a function whose virtual name was deleted.
	ObjNameDeleted
	// ObjLengthDeleted marks a function whose virtual length was deleted.
	ObjLengthDeleted
	// ObjContained marks an object stored inside another object.
	ObjContained
)

// Property flags.
const (
	// PropEnumerable marks a property that enumeration and copying visit.
	PropEnumerable uint8 = 1 << iota
	// PropWritable marks a data property that assignment may change.
	PropWritable
	// PropFixed marks a non-configurable property, which delete refuses.
	PropFixed
	// PropAccessor marks a property whose value is a [KindAccessorPair] object.
	PropAccessor
	// PropPendingStack marks an error's stack not yet read.
	PropPendingStack

	// PropDefault is an ordinary data property.
	PropDefault = PropEnumerable | PropWritable
	// PropHidden is a non-enumerable data property.
	PropHidden = PropWritable
)

// Prop is one own property.
type Prop struct {
	Key   Atom
	Val   Value
	Flags uint8
}

// propIndexMin is the property count above which a [Props] keeps a hash index.
const propIndexMin = 8

// Props is an insertion-ordered list of own properties, indexed by key once
// it grows past a few entries.
type Props struct {
	Items []Prop
	index map[Atom]int
}

// Len returns the number of properties.
func (p *Props) Len() int { return len(p.Items) }

// Find returns the position of key, or -1.
func (p *Props) Find(key Atom) int {
	if p.index != nil {
		if i, ok := p.index[key]; ok {
			return i
		}
		return -1
	}
	for i := range p.Items {
		if p.Items[i].Key == key {
			return i
		}
	}
	return -1
}

// Prop returns the property for key, or nil.
func (p *Props) Prop(key Atom) *Prop {
	if i := p.Find(key); i >= 0 {
		return &p.Items[i]
	}
	return nil
}

// Get returns the value stored under key.
func (p *Props) Get(key Atom) (Value, bool) {
	if i := p.Find(key); i >= 0 {
		return p.Items[i].Val, true
	}
	return Value{}, false
}

// PushNew appends a property known not to exist yet.
func (p *Props) PushNew(key Atom, val Value, flags uint8) {
	p.Items = append(p.Items, Prop{Key: key, Val: val, Flags: flags})
	if p.index != nil {
		p.index[key] = len(p.Items) - 1
	} else if len(p.Items) > propIndexMin {
		p.reindex()
	}
}

// Insert sets key's value and flags, appending it when absent.
func (p *Props) Insert(key Atom, val Value, flags uint8) {
	if i := p.Find(key); i >= 0 {
		p.Items[i].Val = val
		p.Items[i].Flags = flags
		return
	}
	p.PushNew(key, val, flags)
}

// DefineField defines key as an ordinary data property holding val.
func (p *Props) DefineField(key Atom, val Value) { p.Insert(key, val, PropDefault) }

// Remove deletes key, keeping the order of the rest; it reports whether key existed.
func (p *Props) Remove(key Atom) bool {
	// Splice the property out and rebuild the index positions behind it.
	i := p.Find(key)
	if i < 0 {
		return false
	}
	p.Items = append(p.Items[:i], p.Items[i+1:]...)
	if p.index != nil {
		p.reindex()
	}
	return true
}

// retain compacts p.Items in-place to entries where keep returns true and rebuilds the index once.
func (p *Props) retain(keep func(Prop) bool) {
	// Filter properties in-place and rebuild the hash index once at the end.
	out := p.Items[:0]
	for _, prop := range p.Items {
		if keep(prop) {
			out = append(out, prop)
		}
	}
	p.Items = out
	if p.index != nil {
		p.reindex()
	}
}

func (p *Props) reindex() {
	if len(p.Items) <= propIndexMin {
		p.index = nil
		return
	}
	p.index = make(map[Atom]int, len(p.Items))
	for i := range p.Items {
		p.index[p.Items[i].Key] = i
	}
}

// Entry is an own property's key and value.
type Entry struct {
	Key Atom
	Val Value
}

// SparseEntry is one far element of a sparse array.
type SparseEntry struct {
	Index int
	Val   Value
}

// ---------- maps and sets ----------

// MapKeyKind discriminates [MapKey] variants.
type MapKeyKind uint8

// Map key kinds.
const (
	MapKeyUndef MapKeyKind = iota
	MapKeyNull
	MapKeyBool
	MapKeyNum
	MapKeyStr
	MapKeyObj
	MapKeySym
)

// MapKey identifies a Map or Set key under SameValueZero.
type MapKey struct {
	Kind MapKeyKind
	Bool bool
	Bits uint64
	Atom Atom
	ID   ID
}

// MapEntry is one slot of a [MapData]; deleted slots stay as tombstones so
// iteration positions remain stable.
type MapEntry struct {
	Key     MapKey
	RawKey  Value
	Val     Value
	Deleted bool
}

// MapData is the insertion-ordered table behind a Map or Set.
type MapData struct {
	Entries []MapEntry
	Live    int
	index   map[MapKey]int
}

// NewMapData returns an empty table.
func NewMapData() *MapData { return &MapData{index: make(map[MapKey]int)} }

// Get returns the value stored under key.
func (m *MapData) Get(key MapKey) (Value, bool) {
	if i, ok := m.index[key]; ok {
		return m.Entries[i].Val, true
	}
	return Value{}, false
}

// Set stores val under key, keeping the position of an existing entry.
func (m *MapData) Set(key MapKey, raw, val Value) {
	// Overwrite in place when present, otherwise append a new live entry.
	if m.index == nil {
		m.index = make(map[MapKey]int)
	}
	if i, ok := m.index[key]; ok {
		m.Entries[i].Val = val
		return
	}
	m.index[key] = len(m.Entries)
	m.Entries = append(m.Entries, MapEntry{Key: key, RawKey: raw, Val: val})
	m.Live++
}

// Delete removes key, reporting whether it was present.
func (m *MapData) Delete(key MapKey) bool {
	i, ok := m.index[key]
	if !ok {
		return false
	}
	delete(m.index, key)
	m.Entries[i] = MapEntry{Deleted: true}
	m.Live--
	return true
}

// NextEntry returns the first live entry at or after *pos and advances *pos past it.
func (m *MapData) NextEntry(pos *uint64) (Value, Value, bool) {
	for *pos < uint64(len(m.Entries)) {
		e := m.Entries[*pos]
		*pos++
		if !e.Deleted {
			return e.RawKey, e.Val, true
		}
	}
	return UndefVal(), UndefVal(), false
}

// ---------- typed elements ----------

// BytesView is the element store of a typed array.
type BytesView struct {
	// HasElements reports that the view exposes indexed elements.
	HasElements bool
	// IsBig marks BigInt elements, which the numeric fast paths skip.
	IsBig bool
	Data  []float64
}

// GetNum returns element i.
func (b *BytesView) GetNum(i int) (float64, bool) {
	if i < 0 || i >= len(b.Data) {
		return 0, false
	}
	return b.Data[i], true
}

// SetNum stores x as element i; writes out of range are ignored.
func (b *BytesView) SetNum(i int, x float64) {
	if i >= 0 && i < len(b.Data) {
		b.Data[i] = x
	}
}

// ---------- object record ----------

// IterKind selects what a collection iterator yields.
type IterKind uint8

// Iterator kinds.
const (
	IterValues IterKind = iota
	IterKeys
	IterEntries
)

// GenState is a generator's lifecycle state.
type GenState uint8

// Generator states.
const (
	GenSuspended GenState = iota
	GenRunning
	GenCompleted
)

// PromiseState is a promise's settlement state.
type PromiseState uint8

// Promise states.
const (
	PromisePending PromiseState = iota
	PromiseFulfilled
	PromiseRejected
)

// NativeFn is a function implemented in Go.
type NativeFn func(vm *VM, this Value, args []Value) (Value, error)

// Obj is one heap object. Kind selects which of the kind-specific fields are used.
type Obj struct {
	Kind  ObjKindTag
	Flags ObjFlags
	Proto ID
	Props Props
	// Tag is the object's toStringTag, used when describing opaque objects.
	Tag string

	// Items holds array and arguments elements, and a list iterator's values.
	Items []Value

	// Functions.
	FuncName  Atom
	FuncLen   int
	Native    NativeFn
	BoundFn   Value
	BoundThis Value
	BoundArgs []Value

	// Accessor pairs.
	GetFn Value
	SetFn Value

	// Maps and sets.
	MapData *MapData

	// Typed arrays.
	Bytes *BytesView

	// Iterators.
	IterTarget ID
	IterKind   IterKind
	IterPos    uint64
	IterStr    StrID

	// Async-from-sync adapters.
	AsyncSync ID
	AsyncNext Value

	// Generators and promises.
	GenState     GenState
	PromiseState PromiseState
	PromiseValue Value

	// Namespace paths.
	NsRoot   Atom
	NsParent ID
	NsName   Atom

	// HostHooks are a host-items object's get, set and delete functions.
	HostHooks [3]Value

	// ExoticLen is the number of indexed elements an exotic object exposes.
	ExoticLen int
}

// IsCallable reports whether o can be called.
func (o *Obj) IsCallable() bool {
	switch o.Kind {
	case KindClosure, KindNative, KindBound:
		return true
	default:
		return false
	}
}

// IsOpaqueKind reports whether o is a function, promise, generator, iterator
// or namespace path: a value that is not data.
func (o *Obj) IsOpaqueKind() bool {
	switch o.Kind {
	case KindClosure, KindNative, KindBound, KindPromise, KindGenerator,
		KindAsyncGenerator, KindIterHelper, KindArrayIter, KindMapIter,
		KindStrIter, KindListIter, KindExoticIter, KindAsyncFromSync,
		KindNamespace:
		return true
	default:
		return false
	}
}

// ---------- heap ----------

// Heap stores every object; slot 0 is reserved for [NoID].
type Heap struct {
	Objs []*Obj
	// BigInts holds the value of each BigInt, keyed by its object id.
	BigInts map[ID]*big.Int
	// Bytes is the approximate number of bytes the heap holds.
	Bytes uint64

	bigByText map[string]ID
}

// objBytes is the accounting charge for one object record.
const objBytes = 64

// NewHeap returns an empty heap.
func NewHeap() *Heap {
	return &Heap{
		Objs:      []*Obj{nil},
		BigInts:   make(map[ID]*big.Int),
		bigByText: make(map[string]ID),
	}
}

// Alloc stores o and returns its id.
func (h *Heap) Alloc(o *Obj) ID {
	h.Objs = append(h.Objs, o)
	h.Bytes += objBytes + uint64(len(o.Items))*ElementBytes
	return ID(len(h.Objs) - 1)
}

// Get returns the object id.
func (h *Heap) Get(id ID) *Obj { return h.Objs[id] }

// Len returns the number of slots, including the reserved one.
func (h *Heap) Len() int { return len(h.Objs) }

// MarkContained records that v, if an object, is now stored in another object.
func (h *Heap) MarkContained(v Value) {
	if v.Tag == TagObj {
		h.Objs[v.ID].Flags |= ObjContained
	}
}

// IsContained reports whether id has been stored in another object.
func (h *Heap) IsContained(id ID) bool { return h.Objs[id].Flags&ObjContained != 0 }

// ---------- operators and errors ----------

// ArithOp is a binary operator evaluated by [VM.Arith].
type ArithOp uint8

// Binary operators.
const (
	ArithAdd ArithOp = iota
	ArithSub
	ArithMul
	ArithDiv
	ArithMod
	ArithLt
	ArithLe
	ArithGt
	ArithGe
	ArithStrictEq
	ArithStrictNe
)

// ErrorKind classifies a [ThrownError].
type ErrorKind uint8

// Error kinds.
const (
	// DiagThrown is a value thrown by the program.
	DiagThrown ErrorKind = iota
	DiagTypeError
	DiagRangeError
	// DiagInvalidDataValue rejects a value that is not data, such as a function
	// or an un-awaited promise, where data is required.
	DiagInvalidDataValue
)

func (k ErrorKind) name() string {
	switch k {
	case DiagTypeError:
		return "TypeError"
	case DiagRangeError:
		return "RangeError"
	case DiagInvalidDataValue:
		return "InvalidDataValue"
	default:
		return "Error"
	}
}

// Site locates the operand an error concerns.
type Site uint8

// Error sites.
const (
	SiteNone Site = iota
	// SiteObject blames the object being read or written.
	SiteObject
	// SiteKey blames the property key.
	SiteKey
)

// ThrownError carries a thrown program value as a Go error.
type ThrownError struct {
	// Val is the thrown value.
	Val  Value
	Kind ErrorKind
	Site Site
	// Msg is the message of an error the operations raised themselves.
	Msg string
}

// Error implements error.
func (e *ThrownError) Error() string {
	if e.Msg == "" {
		return "uncaught exception"
	}
	return e.Kind.name() + ": " + e.Msg
}

// unawaitedPromiseMsg explains a read from a promise that was not awaited.
const unawaitedPromiseMsg = "This value is an un-awaited Promise; await it first - e.g. `const result = await load(...)`."

// ---------- VM ----------

// VMHooks connect the operations to behaviour implemented elsewhere. Every
// hook is optional; a nil hook falls back to a plain default.
type VMHooks struct {
	// CallClosure runs a program closure.
	CallClosure func(vm *VM, fn, this Value, args []Value) (Value, error)
	// AccessorRead reads a built-in accessor not yet materialised on id.
	AccessorRead func(vm *VM, id ID, key Atom) (Value, error)
	// CollectGen drains a suspended generator into a slice.
	CollectGen func(vm *VM, id ID) ([]Value, error)
	// ResumeGenerator resumes generator id with a request (0 next, 1 return,
	// 2 throw), returning the produced value and whether the generator is done.
	ResumeGenerator func(vm *VM, id ID, mode uint8, received Value) (Value, bool, error)
	// ExoticGet reads key from exotic object id.
	ExoticGet func(vm *VM, id ID, key Atom) (Value, bool)
	// ExoticSet writes key on exotic object id, reporting whether it handled it.
	ExoticSet func(vm *VM, id ID, key Atom, val Value) (bool, error)
	// ExoticDelete deletes key from exotic object id.
	ExoticDelete func(vm *VM, id ID, key Atom) (handled, ok bool, err error)
	// ExoticHasOwn reports whether exotic object id has own key.
	ExoticHasOwn func(vm *VM, id ID, key Atom) bool
	// NamespaceNames lists the members of namespace path id.
	NamespaceNames func(vm *VM, id ID) ([]Atom, error)
	// ResolvePromise fulfils promise id with val.
	ResolvePromise func(vm *VM, id ID, val Value)
	// RejectPromise rejects promise id with reason.
	RejectPromise func(vm *VM, id ID, reason Value)
}

// VM holds the state the operations act on.
type VM struct {
	Heap  *Heap
	Atoms *Strings
	Names Names
	Realm Realm
	Hooks VMHooks

	// CharStrs caches the single-character ASCII strings.
	CharStrs [ASCIICacheLen]StrID

	// FuelUsed counts the work charged by operations.
	FuelUsed uint64

	// ArraysWalked holds while arrays iterate natively, i.e. no program code
	// replaced Array.prototype[Symbol.iterator] or %IteratorPrototype%.next.
	ArraysWalked bool
	// ConvertOK allows conversions that may run program code to restart.
	ConvertOK bool
	// OpAccess makes a setter hit record its setter in SetterHit instead of calling it.
	OpAccess  bool
	SetterHit *Value
	// ReadFault records the first key whose setter could not be called.
	ReadFault *Atom

	// The next method of the iterator most recently opened by GetIterator,
	// kept so its record does not read it twice.
	HasOpened    bool
	OpenedNextID ID
	OpenedNextFn Value
}

// NewVM returns a VM with an empty heap and its built-in prototypes allocated.
func NewVM() *VM {
	atoms := NewStrings()
	vm := &VM{
		Heap:         NewHeap(),
		Atoms:        atoms,
		Names:        newNames(atoms),
		ArraysWalked: true,
		ConvertOK:    true,
	}
	for c := range vm.CharStrs {
		vm.CharStrs[c] = atoms.AtomStr(atoms.Intern(string(rune(c))))
	}

	// Build the prototype graph: everything inherits from Object.prototype.
	r := &vm.Realm
	r.ObjectProto = vm.Heap.Alloc(&Obj{})
	proto := func() ID { return vm.Heap.Alloc(&Obj{Proto: r.ObjectProto}) }
	r.FunctionProto = proto()
	r.ArrayProto = vm.Heap.Alloc(&Obj{Kind: KindArray, Proto: r.ObjectProto})
	r.StringProto = proto()
	r.NumberProto = proto()
	r.BooleanProto = proto()
	r.SymbolProto = proto()
	r.BigIntProto = proto()
	r.ErrorProto = proto()
	r.PromiseProto = proto()
	r.MapProto = proto()
	r.SetProto = proto()
	r.IterProto = proto()
	r.GeneratorProto = vm.Heap.Alloc(&Obj{Proto: r.IterProto})
	r.AsyncGeneratorProto = proto()
	r.AsyncFromSyncProto = proto()
	r.URLProto = proto()
	vm.DefineHidden(r.ErrorProto, vm.Names.Name, vm.atomVal(atoms.Intern("Error")))
	vm.DefineHidden(r.ErrorProto, vm.Names.Message, vm.atomVal(atoms.Intern("")))
	return vm
}

// ---------- constructors ----------

// NewOrdinary allocates an empty ordinary object.
func (vm *VM) NewOrdinary() ID {
	return vm.Heap.Alloc(&Obj{Proto: vm.Realm.ObjectProto})
}

// NewArray allocates an array holding items.
func (vm *VM) NewArray(items []Value) ID {
	for _, v := range items {
		vm.Heap.MarkContained(v)
	}
	return vm.Heap.Alloc(&Obj{Kind: KindArray, Proto: vm.Realm.ArrayProto, Items: items})
}

// NewString stores s as a new string value without interning it.
func (vm *VM) NewString(s string) Value { return StrVal(vm.Atoms.AllocStr(s)) }

// NewBigInt returns the BigInt n; equal values share one id.
func (vm *VM) NewBigInt(n *big.Int) Value {
	text := n.String()
	if id, ok := vm.Heap.bigByText[text]; ok {
		return BigVal(id)
	}
	id := vm.Heap.Alloc(&Obj{Kind: KindBigInt})
	vm.Heap.BigInts[id] = new(big.Int).Set(n)
	vm.Heap.bigByText[text] = id
	return BigVal(id)
}

// NewNative allocates a Go function with the given name and length.
func (vm *VM) NewNative(name string, length int, fn NativeFn) ID {
	return vm.Heap.Alloc(&Obj{
		Kind:     KindNative,
		Proto:    vm.Realm.FunctionProto,
		FuncName: vm.Atoms.Intern(name),
		FuncLen:  length,
		Native:   fn,
	})
}

// NewPromise allocates a pending promise.
func (vm *VM) NewPromise() ID {
	return vm.Heap.Alloc(&Obj{Kind: KindPromise, Proto: vm.Realm.PromiseProto})
}

// NewMap allocates an empty Map.
func (vm *VM) NewMap() ID {
	return vm.Heap.Alloc(&Obj{Kind: KindMap, Proto: vm.Realm.MapProto, MapData: NewMapData()})
}

// NewSet allocates an empty Set.
func (vm *VM) NewSet() ID {
	return vm.Heap.Alloc(&Obj{Kind: KindSet, Proto: vm.Realm.SetProto, MapData: NewMapData()})
}

// NewGenerator allocates a suspended generator; resuming it goes through
// [VMHooks.ResumeGenerator].
func (vm *VM) NewGenerator() ID {
	return vm.Heap.Alloc(&Obj{Kind: KindGenerator, Proto: vm.Realm.GeneratorProto})
}

// NewAsyncGenerator allocates a suspended async generator.
func (vm *VM) NewAsyncGenerator() ID {
	return vm.Heap.Alloc(&Obj{Kind: KindAsyncGenerator, Proto: vm.Realm.AsyncGeneratorProto})
}

// NewNamespace allocates the root of a host namespace path named root.
func (vm *VM) NewNamespace(root string) ID {
	return vm.Heap.Alloc(&Obj{Kind: KindNamespace, NsRoot: vm.Atoms.Intern(root)})
}

// NewHostItems allocates an object whose missing keys are read, written and
// deleted through the host functions get, set and del.
func (vm *VM) NewHostItems(get, set, del Value) ID {
	return vm.Heap.Alloc(&Obj{
		Kind:      KindHostItems,
		Proto:     vm.Realm.ObjectProto,
		HostHooks: [3]Value{get, set, del},
	})
}

// ---------- internal helpers ----------

// Fuel charges n units of work.
func (vm *VM) Fuel(n int) { vm.FuelUsed += uint64(n) }

// atomVal returns atom a's string as a value.
func (vm *VM) atomVal(a Atom) Value { return StrVal(vm.Atoms.AtomStr(a)) }

// charStr returns the one-unit string holding code unit cu.
func (vm *VM) charStr(cu uint16) Value {
	if cu < ASCIICacheLen {
		return StrVal(vm.CharStrs[cu])
	}
	return vm.NewString(EncodeUTF16Unit(cu))
}

// iterResult builds an iterator result object { value, done }.
func (vm *VM) iterResult(val Value, done bool) Value {
	id := vm.NewOrdinary()
	vm.Define(id, vm.Names.Value, val)
	vm.Define(id, vm.Names.Done, BoolVal(done))
	return ObjVal(id)
}

// strictEq implements ===.
func (vm *VM) strictEq(a, b Value) bool {
	if a.Tag == TagUninit {
		a = UndefVal()
	}
	if b.Tag == TagUninit {
		b = UndefVal()
	}
	if a.Tag != b.Tag {
		return false
	}
	switch a.Tag {
	case TagUndef, TagNull:
		return true
	case TagBool:
		return a.Bool == b.Bool
	case TagNum:
		return a.Num == b.Num
	case TagStr:
		return a.Str == b.Str || vm.Atoms.Get(a.Str) == vm.Atoms.Get(b.Str)
	case TagSym:
		return a.Sym == b.Sym
	case TagBig:
		return a.ID == b.ID || vm.Heap.BigInts[a.ID].Cmp(vm.Heap.BigInts[b.ID]) == 0
	default:
		return a.ID == b.ID
	}
}

// call invokes fn with this and args.
func (vm *VM) call(fn, this Value, args []Value) (Value, error) {
	if fn.Tag != TagObj {
		return Value{}, vm.typeError(fmt.Sprintf("%s is not a function.", vm.DescribeData(fn)))
	}
	o := vm.Heap.Get(fn.ID)
	switch o.Kind {
	case KindNative:
		return o.Native(vm, this, args)
	case KindBound:
		all := append(append([]Value(nil), o.BoundArgs...), args...)
		return vm.call(o.BoundFn, o.BoundThis, all)
	case KindClosure:
		if vm.Hooks.CallClosure != nil {
			return vm.Hooks.CallClosure(vm, fn, this, args)
		}
		return UndefVal(), nil
	default:
		return Value{}, vm.typeError(fmt.Sprintf("%s is not a function.", vm.DescribeData(fn)))
	}
}

// callCounted invokes fn as a program call would, charging one unit of fuel.
func (vm *VM) callCounted(fn, this Value, args []Value) (Value, error) {
	vm.Fuel(1)
	return vm.call(fn, this, args)
}

// callsClosure reports whether calling fn runs a program closure.
func (vm *VM) callsClosure(fn Value) bool {
	for fn.Tag == TagObj {
		o := vm.Heap.Get(fn.ID)
		switch o.Kind {
		case KindClosure:
			return true
		case KindBound:
			fn = o.BoundFn
		default:
			return false
		}
	}
	return false
}

// newError raises an error of kind with msg, as an Error object.
func (vm *VM) newError(kind ErrorKind, msg string) *ThrownError {
	id := vm.Heap.Alloc(&Obj{Kind: KindError, Proto: vm.Realm.ErrorProto})
	vm.DefineHidden(id, vm.Names.Name, vm.atomVal(vm.Atoms.Intern(kind.name())))
	vm.DefineHidden(id, vm.Names.Message, vm.NewString(msg))
	return &ThrownError{Val: ObjVal(id), Kind: kind, Msg: msg}
}

func (vm *VM) typeError(msg string) *ThrownError  { return vm.newError(DiagTypeError, msg) }
func (vm *VM) rangeError(msg string) *ThrownError { return vm.newError(DiagRangeError, msg) }
func (vm *VM) invalidData(msg string) *ThrownError {
	return vm.newError(DiagInvalidDataValue, msg)
}

// atSite attributes err to site, when it is an error the operations raised.
func (vm *VM) atSite(err error, site Site) error {
	if te, ok := err.(*ThrownError); ok {
		te.Site = site
	}
	return err
}

// ---------- UTF-16 views of strings ----------
//
// Strings are stored as WTF-8: UTF-8 in which a lone surrogate is encoded as
// its own three-byte sequence. The helpers below index them by UTF-16 code
// unit, as JavaScript does.

// decodeWTF8 decodes one code point at the start of s, accepting encoded surrogates.
func decodeWTF8(s string) (rune, int) {
	if len(s) >= 3 && s[0] == 0xED && s[1] >= 0xA0 && s[1] <= 0xBF && s[2]&0xC0 == 0x80 {
		return rune(s[0]&0x0F)<<12 | rune(s[1]&0x3F)<<6 | rune(s[2]&0x3F), 3
	}
	return utf8.DecodeRuneInString(s)
}

// Len16 returns the length of s in UTF-16 code units.
func Len16(s string) int {
	n := 0
	for i := 0; i < len(s); {
		if s[i] < utf8.RuneSelf {
			n++
			i++
			continue
		}
		r, size := decodeWTF8(s[i:])
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
		i += size
	}
	return n
}

// CodeUnitAt returns the UTF-16 code unit at unit index idx of s.
func CodeUnitAt(s string, idx int) (uint16, bool) {
	if idx < 0 {
		return 0, false
	}
	unit := 0
	for i := 0; i < len(s); {
		if s[i] < utf8.RuneSelf {
			if unit == idx {
				return uint16(s[i]), true
			}
			unit++
			i++
			continue
		}
		r, size := decodeWTF8(s[i:])
		if r >= 0x10000 {
			if idx == unit || idx == unit+1 {
				r -= 0x10000
				if idx == unit {
					return uint16(0xD800 + (r >> 10)), true
				}
				return uint16(0xDC00 + (r & 0x3FF)), true
			}
			unit += 2
		} else {
			if unit == idx {
				return uint16(r), true
			}
			unit++
		}
		i += size
	}
	return 0, false
}

// CodePointAt returns the bytes of the code point starting at byte offset at.
func CodePointAt(s string, at int) (string, bool) {
	if at < 0 || at >= len(s) {
		return "", false
	}
	_, size := decodeWTF8(s[at:])
	return s[at : at+size], true
}

// nextUTF16Unit decodes the next UTF-16 code unit from WTF-8 string s starting at pos.
// When a supplementary code point is decoded, its trailing low surrogate is returned in nextPending.
func nextUTF16Unit(s string, pos int, pending uint16) (unit uint16, nextPos int, nextPending uint16, ok bool) {
	// Emit a buffered low surrogate before decoding the next WTF-8 sequence.
	if pending != 0 {
		return pending, pos, 0, true
	}
	if pos >= len(s) {
		return 0, pos, 0, false
	}
	if s[pos] < utf8.RuneSelf {
		return uint16(s[pos]), pos + 1, 0, true
	}
	r, size := decodeWTF8(s[pos:])
	if r >= 0x10000 {
		r -= 0x10000
		return uint16(0xD800 + (r >> 10)), pos + size, uint16(0xDC00 + (r & 0x3FF)), true
	}
	return uint16(r), pos + size, 0, true
}

// Cmp16 compares a and b by UTF-16 code units, returning -1, 0 or +1.
func Cmp16(a, b string) int {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	if i == len(a) && i == len(b) {
		return 0
	}
	if i == len(a) {
		return -1
	}
	if i == len(b) {
		return 1
	}

	// Back up to the start of the differing code points and compare UTF-16 units.
	for i > 0 && !utf8.RuneStart(a[i]) {
		i--
	}
	ia, ib := i, i
	var pa, pb uint16
	for {
		ua, nia, npa, oka := nextUTF16Unit(a, ia, pa)
		ub, nib, npb, okb := nextUTF16Unit(b, ib, pb)
		if !oka || !okb {
			switch {
			case !oka && !okb:
				return 0
			case !oka:
				return -1
			default:
				return 1
			}
		}
		if ua < ub {
			return -1
		}
		if ua > ub {
			return 1
		}
		ia, pa = nia, npa
		ib, pb = nib, npb
	}
}

// EncodeUTF16Unit returns the WTF-8 encoding of the single code unit u.
func EncodeUTF16Unit(u uint16) string {
	if u >= 0xD800 && u <= 0xDFFF {
		return string([]byte{0xED, byte(0x80 | (u>>6)&0x3F), byte(0x80 | u&0x3F)})
	}
	return string(rune(u))
}
