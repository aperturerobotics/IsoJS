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

// NewSharedItems returns Items reading props in place until first written.
// The caller must not modify props afterwards.
func NewSharedItems(props []Prop) Items {
	return Items{props: props, shared: true}
}

// NewOwnItems returns Items owning props.
func NewOwnItems(props []Prop) Items {
	return Items{props: props}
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

// PropsFromItems builds Props from properties with distinct keys.
func PropsFromItems(items []Prop) Props {
	var p Props
	for i := range items {
		p.PushNew(items[i].Key, items[i].Value(), items[i].Flags)
	}
	return p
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

// NsPathRoot is the Parent of a namespace global itself.
const NsPathRoot uint32 = math.MaxUint32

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

// clonePtr copies the value behind p into a new pointer, keeping nil as nil.
func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// PromiseStateKind is whether a promise is pending, fulfilled, or rejected.
type PromiseStateKind uint8

// Promise states.
const (
	PromisePending PromiseStateKind = iota
	PromiseFulfilled
	PromiseRejected
)

// IterKind selects what an iterator yields.
type IterKind uint8

// Iterator kinds.
const (
	IterKeys IterKind = iota
	IterValues
	IterEntries
)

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

// NativeFn is a built-in's implementation, owned by the runtime.
type NativeFn any

// Cloner is implemented by payloads that copy themselves for CloneBoot.
type Cloner interface {
	Clone() any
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

// NewObjContained returns an object with the given prototype, kind, and
// contained bit.
func NewObjContained(proto *value.Id, kind Kind, contained bool) Obj {
	return Obj{Proto: proto, Kind: kind, Contained: contained}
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
