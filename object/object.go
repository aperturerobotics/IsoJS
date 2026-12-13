// Package object implements heap objects: property storage, object kinds,
// and the insertion-ordered map behind Map, Set, WeakMap, and WeakSet.
package object

import (
	"errors"
	"math"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/aperturerobotics/isojs/value"
)

// Atom is an interned property key: a string's atom or a well-known symbol.
type Atom = uint32

// Well-known symbol atoms. They occupy the lowest atoms; SymLast is the
// highest of them.
const (
	SymIterator Atom = iota
	SymAsyncIterator
	SymToStringTag
	SymToPrimitive
	SymLast = SymToPrimitive
)

// Property flags.
const (
	// FlagEnumerable marks a property that enumeration visits.
	FlagEnumerable uint8 = 1
	// FlagWritable marks a data property that assignment may change.
	FlagWritable uint8 = 2
	// FlagDefault is the flag set of a property made by plain assignment.
	FlagDefault = FlagEnumerable | FlagWritable
	// FlagHidden is the flag set of a non-enumerable built-in property.
	FlagHidden = FlagWritable
	// FlagFixed marks a non-configurable property, which delete refuses.
	FlagFixed uint8 = 4
	// FlagAccessor marks an accessor property: its value is a KindAccessor
	// object holding the getter and setter, and FlagWritable means nothing.
	FlagAccessor uint8 = 8
	// FlagPendingStack marks an error's stack not yet read: its value holds
	// the frame lines, and the header is added on first read.
	FlagPendingStack uint8 = 16
)

// Object flags.
const (
	// FlagNonExtensible marks an object that refuses new properties.
	FlagNonExtensible uint8 = 1
	// FlagFrozen marks a frozen object.
	FlagFrozen uint8 = 2
	// FlagSealed marks a sealed object.
	FlagSealed uint8 = 4
	// FlagNameDeleted marks a function whose own name was deleted; it reads
	// the inherited one.
	FlagNameDeleted uint8 = 8
	// FlagLengthDeleted marks a function whose own length was deleted; it
	// reads the inherited one.
	FlagLengthDeleted uint8 = 16
	// FlagSparse marks an array too long for its items: they hold a dense
	// prefix, and its other elements and its length are own properties.
	FlagSparse uint8 = 32
	// FlagNotCallback marks a built-in that callback sites do not admit.
	FlagNotCallback uint8 = 64
	// FlagAccessors marks an object on which a program accessor was defined at
	// some point, telling bulk readers to take their slow paths.
	FlagAccessors uint8 = 128
)

// Prop is one property: its key, its flags, and its value packed in a Slot.
type Prop struct {
	value value.Slot
	Key   Atom
	Flags uint8
}

// NewProp returns a property with the given key, value, and flags.
func NewProp(key Atom, v value.Value, flags uint8) Prop {
	return Prop{value: value.Pack(v), Key: key, Flags: flags}
}

// Value returns the property's value.
func (p *Prop) Value() value.Value { return p.value.Get() }

// Slot returns the property's packed value.
func (p *Prop) Slot() value.Slot { return p.value }

// SetValue replaces the property's value.
func (p *Prop) SetValue(v value.Value) { p.value = value.Pack(v) }

// SetSlot replaces the property's value with an already packed one.
func (p *Prop) SetSlot(s value.Slot) { p.value = s }

// Items holds an object's properties in insertion order: either its own
// slice, or a shared slice (such as a built-in image's) that is read in place
// and copied on the first write through Own.
type Items struct {
	props  []Prop
	shared bool
}

// NewSharedItems returns Items reading props in place until first written.
// The caller must not modify props afterwards.
func NewSharedItems(props []Prop) Items {
	return Items{props: props, shared: true}
}

// NewOwnItems returns Items owning props.
func NewOwnItems(props []Prop) Items {
	return Items{props: props}
}

// IsShared reports whether the items are still read from a shared slice.
func (it *Items) IsShared() bool { return it.shared }

// Len returns the number of properties.
func (it *Items) Len() int { return len(it.props) }

// Slice returns the properties for reading. Callers must not write through
// it; use Own for writes.
func (it *Items) Slice() []Prop { return it.props }

// Own returns the properties as this object's own slice, copying them from
// the shared slice first if they are still shared.
func (it *Items) Own() *[]Prop {
	if it.shared {
		it.props = slices.Clone(it.props)
		it.shared = false
	}
	return &it.props
}

// Clone returns a copy: shared items stay shared, own items are copied.
func (it *Items) Clone() Items {
	if it.shared {
		return *it
	}
	return Items{props: slices.Clone(it.props)}
}

// capacity returns the owned capacity, or zero for shared items.
func (it *Items) capacity() int {
	if it.shared {
		return 0
	}
	return cap(it.props)
}

// indexThreshold is the property count above which Props keeps a hash index.
const indexThreshold = 12

// minInitialPropsCap is the capacity of a property list's first allocation:
// most objects are small.
const minInitialPropsCap = 2

// UTF-16 surrogate ranges.
const (
	utf16HighSurrogateMin = 0xd800
	utf16HighSurrogateMax = 0xdbff
	utf16LowSurrogateMin  = 0xdc00
	utf16LowSurrogateMax  = 0xdfff
)

// jsonControlLimit is the first code point JSON need not escape.
const jsonControlLimit = 0x20

// Props holds insertion-ordered properties. Small objects scan linearly;
// larger ones keep a hash index from key to position.
type Props struct {
	Items Items
	index map[Atom]uint32
}

// PropsFromItems builds Props from properties with distinct keys.
func PropsFromItems(items []Prop) Props {
	var p Props
	for i := range items {
		p.PushNew(items[i].Key, items[i].Value(), items[i].Flags)
	}
	return p
}

// ReserveExact makes room for exactly n more properties, for an object whose
// property count is known when it is made.
func (p *Props) ReserveExact(n int) {
	own := p.Items.Own()
	reserveExact(own, n)
}

// reserveExact grows s so that its capacity is at least len(s)+n, allocating
// exactly that when it must grow.
func reserveExact(s *[]Prop, n int) {
	// Allocate an exact backing slice only when existing capacity is insufficient.
	if cap(*s)-len(*s) >= n {
		return
	}
	grown := make([]Prop, len(*s), len(*s)+n)
	copy(grown, *s)
	*s = grown
}

// DefineField defines key with FlagDefault, replacing any existing value and
// flags. Small pre-sized objects take a fast path that skips the index.
func (p *Props) DefineField(key Atom, v value.Value) {
	// Fast path: unindexed, owned, and with spare capacity.
	if p.index == nil && !p.Items.shared && len(p.Items.props) < indexThreshold && len(p.Items.props) < cap(p.Items.props) {
		items := p.Items.props
		for i := range items {
			if items[i].Key == key {
				items[i].SetValue(v)
				items[i].Flags = FlagDefault
				return
			}
		}
		p.Items.props = append(items, NewProp(key, v, FlagDefault))
		return
	}

	// General path.
	if i, ok := p.Find(key); ok {
		own := *p.Items.Own()
		own[i].SetValue(v)
		own[i].Flags = FlagDefault
		return
	}
	p.PushNew(key, v, FlagDefault)
}

// Shared returns Props reading these properties in place, copied on first
// write. The receiver's properties must not change afterwards.
func (p *Props) Shared() Props {
	return Props{Items: NewSharedItems(p.Items.props), index: cloneIndex(p.index)}
}

// Clone returns an independent copy; shared items stay shared.
func (p *Props) Clone() Props {
	return Props{Items: p.Items.Clone(), index: cloneIndex(p.index)}
}

// cloneIndex copies an index map, keeping nil as nil.
func cloneIndex(m map[Atom]uint32) map[Atom]uint32 {
	// Copy the atom index map while preserving nil for unindexed Props.
	if m == nil {
		return nil
	}
	out := make(map[Atom]uint32, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// Find returns the position of key and whether it is present.
func (p *Props) Find(key Atom) (int, bool) {
	if p.index != nil {
		i, ok := p.index[key]
		return int(i), ok
	}
	for i := range p.Items.props {
		if p.Items.props[i].Key == key {
			return i, true
		}
	}
	return 0, false
}

// Get returns the value of key and whether it is present.
func (p *Props) Get(key Atom) (value.Value, bool) {
	i, ok := p.Find(key)
	if !ok {
		return value.Undef(), false
	}
	return p.Items.props[i].Value(), true
}

// Prop returns a copy of the property key, data or accessor, and whether it
// is present.
func (p *Props) Prop(key Atom) (Prop, bool) {
	i, ok := p.Find(key)
	if !ok {
		return Prop{}, false
	}
	return p.Items.props[i], true
}

// Insert sets key's value, keeping its flags if present, or appends it with
// flags if absent.
func (p *Props) Insert(key Atom, v value.Value, flags uint8) {
	if i, ok := p.Find(key); ok {
		(*p.Items.Own())[i].SetValue(v)
		return
	}
	p.PushNew(key, v, flags)
}

// PushNew appends a key known to be absent.
func (p *Props) PushNew(key Atom, v value.Value, flags uint8) {
	// Reserve space for the initial small allocation and append the new property.
	i := p.Items.Len()

	// The first allocation holds two properties: most objects are small.
	if p.Items.capacity() == 0 {
		n := p.Items.Len()
		reserveExact(p.Items.Own(), max(n, minInitialPropsCap))
	}
	own := p.Items.Own()
	*own = append(*own, NewProp(key, v, flags))

	// Maintain or build the index.
	if p.index != nil {
		p.index[key] = uint32(i)
	} else if len(*own) > indexThreshold {
		p.rebuildIndex()
	}
}

// InsertBefore puts a key known to be absent just before the property
// before, or last if before is absent.
func (p *Props) InsertBefore(before, key Atom, v value.Value, flags uint8) {
	i, ok := p.Find(before)
	if !ok {
		p.PushNew(key, v, flags)
		return
	}
	own := p.Items.Own()
	*own = slices.Insert(*own, i, NewProp(key, v, flags))
	if p.index != nil || len(*own) > indexThreshold {
		p.rebuildIndex()
	}
}

// Remove deletes key and reports whether it was present.
func (p *Props) Remove(key Atom) bool {
	i, ok := p.Find(key)
	if !ok {
		return false
	}
	own := p.Items.Own()
	*own = slices.Delete(*own, i, i+1)
	if p.index != nil {
		p.rebuildIndex()
	}
	return true
}

// Len returns the number of properties.
func (p *Props) Len() int { return p.Items.Len() }

// rebuildIndex recomputes the key-to-position index from the items.
func (p *Props) rebuildIndex() {
	m := make(map[Atom]uint32, len(p.Items.props))
	for i := range p.Items.props {
		m[p.Items.props[i].Key] = uint32(i)
	}
	p.index = m
}

// Accessor holds an accessor property's getter and setter; a missing half is
// undefined.
type Accessor struct {
	Get value.Value
	Set value.Value
}

// NsPathRoot is the Parent of a namespace global itself.
const NsPathRoot uint32 = math.MaxUint32

// NsPath is a path into a host namespace among the globals: the path it was
// read from (Parent) and the name read (Name). A namespace global has no
// parent, and its name is the global's label.
type NsPath struct {
	Parent uint32
	Name   Atom
}

// IsRoot reports whether p is a namespace global itself.
func (p NsPath) IsRoot() bool { return p.Parent == NsPathRoot }

// HostString is a host string: valid UTF-8 text, or UTF-16 code units that
// may contain unpaired surrogates.
type HostString struct {
	s       string
	units   []uint16
	isUnits bool
}

// HostStringFromString returns a HostString holding s.
func HostStringFromString(s string) HostString {
	return HostString{s: s}
}

// HostStringFromUTF16 returns a HostString holding units. Well-formed UTF-16
// is stored as text; units with unpaired surrogates are kept as they are.
func HostStringFromUTF16(units []uint16) HostString {
	if wellFormedUTF16(units) {
		return HostString{s: string(utf16.Decode(units))}
	}
	return HostString{units: slices.Clone(units), isUnits: true}
}

// AsString returns the text and true, or false if the string holds an
// unpaired surrogate.
func (h HostString) AsString() (string, bool) {
	if h.isUnits {
		return "", false
	}
	return h.s, true
}

// wellFormedUTF16 reports whether units contain no unpaired surrogates.
func wellFormedUTF16(units []uint16) bool {
	for i := 0; i < len(units); i++ {
		u := units[i]
		switch {
		case u >= utf16HighSurrogateMin && u <= utf16HighSurrogateMax:
			if i+1 >= len(units) || units[i+1] < utf16LowSurrogateMin || units[i+1] > utf16LowSurrogateMax {
				return false
			}
			i++
		case u >= utf16LowSurrogateMin && u <= utf16LowSurrogateMax:
			return false
		}
	}
	return true
}

// NsRef is a namespace path spelled out: the global it is under, by its
// label's atom, and the names below it.
type NsRef struct {
	Root Atom
	Keys []HostString
}

// PushMember appends ".key" to out when key is an ASCII identifier, or
// "[json]" with key as a JSON string literal otherwise. Unpaired surrogates
// are escaped, so the result is always well formed.
func PushMember(out *strings.Builder, key HostString) {
	if s, ok := key.AsString(); ok && isIdent(s) {
		out.WriteByte('.')
		out.WriteString(s)
		return
	}
	out.WriteByte('[')
	writeJSONString(out, key)
	out.WriteByte(']')
}

// isIdent reports whether s matches [A-Za-z_$][A-Za-z0-9_$]*.
func isIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		alpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '$'
		if !alpha && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// writeJSONString writes key as a quoted JSON string literal.
func writeJSONString(out *strings.Builder, key HostString) {
	out.WriteByte('"')
	if s, ok := key.AsString(); ok {
		for _, r := range s {
			writeJSONRune(out, r)
		}
	} else {
		// Walk code units, pairing surrogates and escaping lone ones.
		u := key.units
		for i := 0; i < len(u); i++ {
			c := u[i]
			if c >= utf16HighSurrogateMin && c <= utf16HighSurrogateMax && i+1 < len(u) && u[i+1] >= utf16LowSurrogateMin && u[i+1] <= utf16LowSurrogateMax {
				writeJSONRune(out, utf16.DecodeRune(rune(c), rune(u[i+1])))
				i++
				continue
			}
			if c >= utf16HighSurrogateMin && c <= utf16LowSurrogateMax {
				writeUnicodeEscape(out, c)
				continue
			}
			writeJSONRune(out, rune(c))
		}
	}
	out.WriteByte('"')
}

// writeJSONRune writes one scalar value with JSON.stringify escaping.
func writeJSONRune(out *strings.Builder, r rune) {
	switch r {
	case '"':
		out.WriteString("\\\"")
	case '\\':
		out.WriteString("\\\\")
	case '\b':
		out.WriteString("\\b")
	case '\f':
		out.WriteString("\\f")
	case '\n':
		out.WriteString("\\n")
	case '\r':
		out.WriteString("\\r")
	case '\t':
		out.WriteString("\\t")
	default:
		if r < jsonControlLimit {
			writeUnicodeEscape(out, uint16(r))
			return
		}
		out.WriteRune(r)
	}
}

// writeUnicodeEscape writes \uXXXX with lowercase hex digits.
func writeUnicodeEscape(out *strings.Builder, c uint16) {
	const hex = "0123456789abcdef"
	out.WriteString("\\u")
	out.WriteByte(hex[c>>12&0xf])
	out.WriteByte(hex[c>>8&0xf])
	out.WriteByte(hex[c>>4&0xf])
	out.WriteByte(hex[c&0xf])
}

// Site names the part of a raising member expression a source offset is taken
// from.
type Site uint8

// CallSite locates a program call: its source offset and loaded module source.
type CallSite struct {
	Offset uint32
	Source uint32
}

// Failure is a failure the interpreter or host raised, kept on the error
// object so a rethrow reports the same diagnostic.
type Failure struct {
	// Kind is the diagnostic kind's name.
	Kind    string
	Message string
	// Offset is the source offset of the raising instruction, set when first
	// thrown.
	Offset *uint32
	// Source is the loaded module source index Offset belongs to.
	Source uint32
	// Site is the part of the raising member expression Offset is taken from.
	Site Site
	// Host marks a host's failure: uncaught, it fails as an Error with its
	// message, its kind kept.
	Host bool
	// Trace is the program's stack where it was first thrown, as stack lines.
	Trace *string
}

// Clone returns a deep copy of f, or nil for nil.
func (f *Failure) Clone() *Failure {
	if f == nil {
		return nil
	}
	c := *f
	c.Offset = clonePtr(f.Offset)
	c.Trace = clonePtr(f.Trace)
	return &c
}

// Thrown records where the run first saw a value thrown, and the program's
// stack there as stack lines.
type Thrown struct {
	Offset *uint32
	Source uint32
	Trace  *string
}

// Clone returns a deep copy of t, or nil for nil.
func (t *Thrown) Clone() *Thrown {
	if t == nil {
		return nil
	}
	c := *t
	c.Offset = clonePtr(t.Offset)
	c.Trace = clonePtr(t.Trace)
	return &c
}

// clonePtr copies the value behind p into a new pointer, keeping nil as nil.
func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// FuncProto is a compiled function's prototype, shared by every closure of it.
// Code holds the runtime's compiled representation.
type FuncProto struct {
	Name string
	Code any
}

// Closure is a program function: its prototype, captured cells, and bindings.
type Closure struct {
	// Proto and Upvals are shared, not copied, by Clone.
	Proto  *FuncProto
	Upvals []uint32
	This   value.Value
	// Home is the object a method was defined on, which super reads from;
	// undefined for others.
	Home value.Value
	// Fields is a class constructor's instance field initializer, or for a
	// function of built-in code, the source offset of the program's call.
	Fields value.Value
}

// Clone returns a copy of c sharing its prototype and cells, or nil for nil.
func (c *Closure) Clone() *Closure {
	if c == nil {
		return nil
	}
	out := *c
	return &out
}

// PromiseStateKind is whether a promise is pending, fulfilled, or rejected.
type PromiseStateKind uint8

// Promise states.
const (
	PromisePending PromiseStateKind = iota
	PromiseFulfilled
	PromiseRejected
)

// PromiseState is a promise's state and, once settled, its value or reason.
type PromiseState struct {
	Kind  PromiseStateKind
	Value value.Value
}

// Reaction is a pending promise reaction, owned by the runtime.
type Reaction struct {
	Data any
}

// PromiseData is a promise's state, its pending reactions, and where it was
// made and rejected.
type PromiseData struct {
	State     PromiseState
	Reactions []Reaction
	// Site is where the program made it; a reason it rejects with, not located
	// yet, is thrown there.
	Site *CallSite
	// Thrown is where its rejection reason was thrown, once rejected.
	Thrown *Thrown
}

// IterKind selects what an iterator yields.
type IterKind uint8

// Iterator kinds.
const (
	IterKeys IterKind = iota
	IterValues
	IterEntries
)

// SavedFrame is a suspended frame and its value stack, owned by the runtime.
type SavedFrame struct {
	Data any
}

// GenStateKind is whether a generator is suspended, running, or done.
type GenStateKind uint8

// Generator states.
const (
	// GenSuspended is not running: Frame holds its frame and value stack.
	GenSuspended GenStateKind = iota
	// GenRunning is running on its own stack: Frame holds the stack of
	// whoever resumed it, until it yields or finishes.
	GenRunning
	// GenDone has finished.
	GenDone
)

// GenState is a generator's state and its saved frame when not done.
type GenState struct {
	Kind  GenStateKind
	Frame *SavedFrame
}

// AsyncPhase is where an async generator is.
type AsyncPhase uint8

// Async generator phases.
const (
	AsyncPhaseStart AsyncPhase = iota
	// AsyncPhaseYield is suspended at a yield, waiting for a request.
	AsyncPhaseYield
	// AsyncPhaseExecuting is running, or suspended at an await in its body.
	AsyncPhaseExecuting
	// AsyncPhaseAwaitingReturn is settling a return request after the body
	// ended.
	AsyncPhaseAwaitingReturn
	AsyncPhaseCompleted
)

// AsyncRequest is a next, throw, or return request (Kind 0, 1, 2) and the
// promise it answers.
type AsyncRequest struct {
	Kind    uint8
	Value   value.Value
	Promise value.Id
}

// AsyncGen is an async generator: its body, where it is, and the requests
// waiting for it.
type AsyncGen struct {
	State GenState
	Phase AsyncPhase
	Queue []AsyncRequest
}

// FastMath names built-ins a call can evaluate directly on slots without
// building a native argument slice.
type FastMath uint8

// FastMath built-ins.
const (
	FastMathNone FastMath = iota
	FastMathGeneratorNext
	FastMathStrCharCodeAt
	FastMathFloor
	FastMathCeil
	FastMathTrunc
	FastMathRound
	FastMathAbs
	FastMathSqrt
	FastMathSin
	FastMathCos
	FastMathLog
	FastMathFround
	FastMathMin
	FastMathMax
	FastMathImul
)

// CombKind is which Promise combinator a Combinator serves.
type CombKind uint8

// Combinator kinds.
const (
	CombAll CombKind = iota
	CombAllSettled
	CombAny
)

// Combinator is the shared state of a Promise.all-family combinator.
type Combinator struct {
	Kind      CombKind
	Promise   value.Id
	Values    []value.Value
	Remaining int
}

// Clone returns a deep copy of c, or nil for nil.
func (c *Combinator) Clone() *Combinator {
	if c == nil {
		return nil
	}
	out := *c
	out.Values = slices.Clone(c.Values)
	return &out
}

// NativeFn is a built-in's implementation, owned by the runtime.
type NativeFn any

// Cloner is implemented by payloads that copy themselves for CloneBoot.
type Cloner interface {
	Clone() any
}

// Payload holds runtime-owned data for a kind whose concrete type lives
// outside this package. Clone copies it through Cloner when it implements it,
// and shares it otherwise.
type Payload struct {
	Data any
}

// Clone returns a copy of p.
func (p *Payload) Clone() *Payload {
	if p == nil {
		return nil
	}
	if c, ok := p.Data.(Cloner); ok {
		return &Payload{Data: c.Clone()}
	}
	return &Payload{Data: p.Data}
}

// UrlData is a URL object's serialized URL and its URLSearchParams object,
// if one was made.
type UrlData struct {
	URL    string
	Params *value.Id
}

// SearchParamsData is a URLSearchParams object's pairs and its URL object,
// if it belongs to one.
type SearchParamsData struct {
	List [][2]string
	URL  *value.Id
}

// HeaderList is a Headers object's name/value pairs.
type HeaderList struct {
	List [][2]string
}

// Kind is an object's kind and the state particular to it. Concrete kinds are
// the pointer types defined in this package.
type Kind interface {
	isKind()
}

// Object kinds.
type (
	// KindOrdinary is a plain object.
	KindOrdinary struct{}
	// KindArray is an array's dense elements.
	KindArray struct{ Items []value.Value }
	// KindArguments is an arguments object's elements.
	KindArguments struct{ Items []value.Value }
	// KindClosure is a program function.
	KindClosure struct{ Closure *Closure }
	// KindNative is a built-in function.
	KindNative struct {
		F      NativeFn
		Data   value.Value
		Name   Atom
		Length uint8
		Ctor   bool
		Fast   FastMath
	}
	// KindBound is a bound function: target, bound this, and bound arguments.
	KindBound struct {
		Target value.Value
		This   value.Value
		Args   []value.Value
	}
	// KindError is an error object and the failure it carries, if any.
	KindError struct{ Failure *Failure }
	// KindPromise is a promise.
	KindPromise struct{ Data *PromiseData }
	// KindMap is a Map's entries.
	KindMap struct{ Map *OrderedMap }
	// KindSet is a Set's entries.
	KindSet struct{ Map *OrderedMap }
	// KindGenerator is a generator.
	KindGenerator struct{ State GenState }
	// KindArrayIter is an iterator over an array.
	KindArrayIter struct {
		Target value.Id
		Pos    uint32
		Kind   IterKind
	}
	// KindMapIter is an iterator over a Map or Set; Pos is the logical
	// position to continue from, math.MaxUint64 once done.
	KindMapIter struct {
		Target value.Id
		Pos    uint64
		Kind   IterKind
	}
	// KindStrIter is an iterator over a string.
	KindStrIter struct {
		S   value.StrId
		Pos uint32
	}
	// KindListIter is an iterator over a shared list of values.
	KindListIter struct {
		Items []value.Value
		Pos   uint32
	}
	// KindNamespace is a path into a host namespace among the globals.
	KindNamespace struct{ Path NsPath }
	// KindHostItems is an object whose keys missing from it and its
	// prototypes are the host's; Hooks are get, set, and delete.
	KindHostItems struct{ Hooks [3]value.Value }
	// KindResolvers is the shared state of a promise's resolve/reject pair.
	KindResolvers struct {
		Promise value.Id
		Done    bool
	}
	// KindCombinator is the shared state of a Promise.all-family combinator.
	KindCombinator struct{ Combinator *Combinator }
	// KindRegExp is a regular expression.
	KindRegExp struct{ Data *Payload }
	// KindDate is a Date's time value.
	KindDate struct{ Time float64 }
	// KindBytes is an ArrayBuffer or typed array view.
	KindBytes struct{ Data *Payload }
	// KindStorage is a typed array buffer's bytes, never seen by programs.
	KindStorage struct{ Bytes []byte }
	// KindTextDecoder is a TextDecoder.
	KindTextDecoder struct{ Data *Payload }
	// KindWeakMap is a WeakMap's entries.
	KindWeakMap struct{ Map *OrderedMap }
	// KindWeakSet is a WeakSet's entries.
	KindWeakSet struct{ Map *OrderedMap }
	// KindIterHelper is an iterator helper.
	KindIterHelper struct{ Data *Payload }
	// KindUrl is a URL object.
	KindUrl struct{ Data *UrlData }
	// KindSearchParams is a URLSearchParams object.
	KindSearchParams struct{ Data *SearchParamsData }
	// KindHeaders is a Headers object.
	KindHeaders struct{ Data *HeaderList }
	// KindCross is a crossing to the host in progress.
	KindCross struct{ Data *Payload }
	// KindExoticIter is a live iterator over a standard-library collection.
	KindExoticIter struct {
		Target value.Id
		Pos    uint32
		Kind   IterKind
	}
	// KindAsyncGenerator is an async generator.
	KindAsyncGenerator struct{ Gen *AsyncGen }
	// KindAsyncFromSync is an async iterator over a sync one.
	KindAsyncFromSync struct {
		Sync value.Id
		Next value.Value
	}
	// KindAccessor is an accessor property's getter and setter, never
	// reachable as a value.
	KindAccessor struct{ Accessor *Accessor }
	// KindBigInt is a BigInt's integer, never reachable as an object.
	KindBigInt struct{ Num *Payload }
)

func (*KindOrdinary) isKind()       {}
func (*KindArray) isKind()          {}
func (*KindArguments) isKind()      {}
func (*KindClosure) isKind()        {}
func (*KindNative) isKind()         {}
func (*KindBound) isKind()          {}
func (*KindError) isKind()          {}
func (*KindPromise) isKind()        {}
func (*KindMap) isKind()            {}
func (*KindSet) isKind()            {}
func (*KindGenerator) isKind()      {}
func (*KindArrayIter) isKind()      {}
func (*KindMapIter) isKind()        {}
func (*KindStrIter) isKind()        {}
func (*KindListIter) isKind()       {}
func (*KindNamespace) isKind()      {}
func (*KindHostItems) isKind()      {}
func (*KindResolvers) isKind()      {}
func (*KindCombinator) isKind()     {}
func (*KindRegExp) isKind()         {}
func (*KindDate) isKind()           {}
func (*KindBytes) isKind()          {}
func (*KindStorage) isKind()        {}
func (*KindTextDecoder) isKind()    {}
func (*KindWeakMap) isKind()        {}
func (*KindWeakSet) isKind()        {}
func (*KindIterHelper) isKind()     {}
func (*KindUrl) isKind()            {}
func (*KindSearchParams) isKind()   {}
func (*KindHeaders) isKind()        {}
func (*KindCross) isKind()          {}
func (*KindExoticIter) isKind()     {}
func (*KindAsyncGenerator) isKind() {}
func (*KindAsyncFromSync) isKind()  {}
func (*KindAccessor) isKind()       {}
func (*KindBigInt) isKind()         {}

// Errors CloneBoot returns for kinds a finished boot image cannot hold.
var (
	ErrBootPendingReactions = errors.New("boot module left pending promise reactions")
	ErrBootActive           = errors.New("boot module left an active generator or host crossing")
)

// Obj is a heap object.
type Obj struct {
	Proto *value.Id
	Props Props
	Kind  Kind
	Flags uint8
	// Contained is set once a reference to this object has been stored in a
	// data container; an uncontained object can only form a cycle with itself.
	Contained bool
	// Visit is the JSON.stringify walk that last visited it.
	Visit uint32
}

// NewObj returns an object with the given prototype and kind.
func NewObj(proto *value.Id, kind Kind) Obj {
	return Obj{Proto: proto, Kind: kind}
}

// NewObjContained returns an object with the given prototype, kind, and
// contained bit.
func NewObjContained(proto *value.Id, kind Kind, contained bool) Obj {
	return Obj{Proto: proto, Kind: kind, Contained: contained}
}

// IsCallable reports whether o is a function: a closure, native, bound
// function, or a namespace path below a global.
func (o *Obj) IsCallable() bool {
	switch k := o.Kind.(type) {
	case *KindClosure, *KindNative, *KindBound:
		return true
	case *KindNamespace:
		return !k.Path.IsRoot()
	default:
		return false
	}
}

// CloneBase returns a run's copy of an object of a built-in image, whose
// kinds are the few with nothing a run owns alone. Its properties stay shared
// with o until the run writes one, so o must not change afterwards. It
// panics for any other kind, which a fresh runtime never makes.
func (o *Obj) CloneBase() Obj {
	var kind Kind
	switch k := o.Kind.(type) {
	case *KindOrdinary:
		kind = &KindOrdinary{}
	case *KindArray:
		kind = &KindArray{Items: slices.Clone(k.Items)}
	case *KindNative:
		c := *k
		kind = &c
	case *KindAccessor:
		kind = &KindAccessor{Accessor: clonePtr(k.Accessor)}
	case *KindNamespace:
		c := *k
		kind = &c
	case *KindError:
		if k.Failure != nil {
			panic("object: a fresh runtime makes no error with a failure")
		}
		kind = &KindError{}
	case *KindDate:
		c := *k
		kind = &c
	default:
		panic("object: a fresh runtime makes no object of this kind")
	}
	return Obj{
		Proto:     clonePtr(o.Proto),
		Props:     o.Props.Shared(),
		Kind:      kind,
		Flags:     o.Flags,
		Contained: true,
	}
}

// CloneBoot clones an object of a cached boot image into a fresh heap,
// keeping shared items shared and copying owned ones. It fails only for
// live runtime-only kinds a finished synchronous boot cannot leave: promises
// with pending reactions, active generators, host crossings, and async
// generators.
func (o *Obj) CloneBoot() (Obj, error) {
	kind, err := cloneBootKind(o.Kind)
	if err != nil {
		return Obj{}, err
	}
	return Obj{
		Proto:     clonePtr(o.Proto),
		Props:     o.Props.Clone(),
		Kind:      kind,
		Flags:     o.Flags,
		Contained: o.Contained,
	}, nil
}

// cloneBootKind copies one kind for CloneBoot.
func cloneBootKind(kind Kind) (Kind, error) {
	switch k := kind.(type) {
	case *KindOrdinary:
		return &KindOrdinary{}, nil
	case *KindArray:
		return &KindArray{Items: slices.Clone(k.Items)}, nil
	case *KindArguments:
		return &KindArguments{Items: slices.Clone(k.Items)}, nil
	case *KindClosure:
		return &KindClosure{Closure: k.Closure.Clone()}, nil
	case *KindNative:
		c := *k
		return &c, nil
	case *KindBound:
		return &KindBound{Target: k.Target, This: k.This, Args: slices.Clone(k.Args)}, nil
	case *KindError:
		return &KindError{Failure: k.Failure.Clone()}, nil

	// Settled promises clone cleanly; pending reactions cannot be cached.
	case *KindPromise:
		if k.Data == nil {
			return &KindPromise{}, nil
		}
		if len(k.Data.Reactions) != 0 {
			return nil, ErrBootPendingReactions
		}
		return &KindPromise{Data: &PromiseData{
			State:  k.Data.State,
			Site:   clonePtr(k.Data.Site),
			Thrown: k.Data.Thrown.Clone(),
		}}, nil

	// Collections copy their maps.
	case *KindMap:
		return &KindMap{Map: k.Map.Clone()}, nil
	case *KindSet:
		return &KindSet{Map: k.Map.Clone()}, nil
	case *KindWeakMap:
		return &KindWeakMap{Map: k.Map.Clone()}, nil
	case *KindWeakSet:
		return &KindWeakSet{Map: k.Map.Clone()}, nil

	// Only finished generators survive a boot.
	case *KindGenerator:
		if k.State.Kind != GenDone {
			return nil, ErrBootActive
		}
		return &KindGenerator{State: GenState{Kind: GenDone}}, nil

	// Plain-data kinds copy field by field.
	case *KindArrayIter:
		c := *k
		return &c, nil
	case *KindMapIter:
		c := *k
		return &c, nil
	case *KindStrIter:
		c := *k
		return &c, nil
	case *KindListIter:
		// The list is shared, as an immutable list would be.
		c := *k
		return &c, nil
	case *KindNamespace:
		c := *k
		return &c, nil
	case *KindHostItems:
		c := *k
		return &c, nil
	case *KindResolvers:
		c := *k
		return &c, nil
	case *KindCombinator:
		return &KindCombinator{Combinator: k.Combinator.Clone()}, nil
	case *KindRegExp:
		return &KindRegExp{Data: k.Data.Clone()}, nil
	case *KindDate:
		c := *k
		return &c, nil
	case *KindBytes:
		return &KindBytes{Data: k.Data.Clone()}, nil
	case *KindStorage:
		return &KindStorage{Bytes: slices.Clone(k.Bytes)}, nil
	case *KindTextDecoder:
		return &KindTextDecoder{Data: k.Data.Clone()}, nil
	case *KindIterHelper:
		return &KindIterHelper{Data: k.Data.Clone()}, nil
	case *KindUrl:
		if k.Data == nil {
			return &KindUrl{}, nil
		}
		return &KindUrl{Data: &UrlData{URL: k.Data.URL, Params: clonePtr(k.Data.Params)}}, nil
	case *KindSearchParams:
		if k.Data == nil {
			return &KindSearchParams{}, nil
		}
		return &KindSearchParams{Data: &SearchParamsData{List: slices.Clone(k.Data.List), URL: clonePtr(k.Data.URL)}}, nil
	case *KindHeaders:
		if k.Data == nil {
			return &KindHeaders{}, nil
		}
		return &KindHeaders{Data: &HeaderList{List: slices.Clone(k.Data.List)}}, nil
	case *KindExoticIter:
		c := *k
		return &c, nil
	case *KindAsyncFromSync:
		c := *k
		return &c, nil
	case *KindAccessor:
		return &KindAccessor{Accessor: clonePtr(k.Accessor)}, nil
	case *KindBigInt:
		return &KindBigInt{Num: k.Num.Clone()}, nil

	// Live runtime-only kinds cannot be in a finished boot image.
	case *KindCross, *KindAsyncGenerator:
		return nil, ErrBootActive
	default:
		return nil, errors.New("object: unknown kind")
	}
}
