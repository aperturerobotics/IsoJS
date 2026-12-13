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
	// IterForOf is a for...of loop.
	IterForOf uint8 = iota
	// IterSpread is a spread element.
	IterSpread
	// IterDestructure is an array destructuring pattern.
	IterDestructure
	// IterDelegate is a yield* delegation.
	IterDelegate
	// IterForAwait is a for await...of loop.
	IterForAwait
)

// Iterator requests: which method of a delegated iterator a step calls.
const (
	// ReqNext calls the next method.
	ReqNext uint8 = iota
	// ReqThrow calls the throw method.
	ReqThrow
	// ReqReturn calls the return method.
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
	// NoID is the id that names no object.
	NoID ID = 0
	// NoAtom is the atom that names no key.
	NoAtom Atom = 0
	// NoStr is the id that names no string.
	NoStr StrID = 0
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
	// SymIterator is the well-known Symbol.iterator.
	SymIterator Atom = iota + 1
	// SymAsyncIterator is the well-known Symbol.asyncIterator.
	SymAsyncIterator
	// SymToPrimitive is the well-known Symbol.toPrimitive.
	SymToPrimitive
	// SymToStringTag is the well-known Symbol.toStringTag.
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
	// TagUndef tags undefined.
	TagUndef Tag = iota
	// TagNull tags null.
	TagNull
	// TagBool tags a boolean, held in Bool.
	TagBool
	// TagNum tags a number, held in Num.
	TagNum
	// TagStr tags a string, held in Str.
	TagStr
	// TagObj tags an object, held in ID.
	TagObj
	// TagSym tags a symbol, held in Sym.
	TagSym
	// TagBig tags a BigInt, held in ID.
	TagBig
	// TagUninit marks an array hole or an accessor not yet materialised.
	TagUninit
)

// Value is a program value. Only the field selected by Tag is meaningful:
// Bool, Num, Str (strings), ID (objects and BigInts) or Sym (symbols).
type Value struct {
	// Tag selects which of the other fields holds the value.
	Tag Tag
	// Bool is the value of a boolean.
	Bool bool
	// Num is the value of a number.
	Num float64
	// Str is the string of a string value.
	Str StrID
	// ID is the object or BigInt of an object or BigInt value.
	ID ID
	// Sym is the atom of a symbol value.
	Sym Atom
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

// ---------- realm ----------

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

// ---------- objects ----------

// ObjKindTag says what sort of object an [Obj] is.
type ObjKindTag uint8

// Object kinds.
const (
	// KindOrdinary is a plain object.
	KindOrdinary ObjKindTag = iota
	// KindArray is an array.
	KindArray
	// KindArguments is an arguments object.
	KindArguments
	// KindClosure is a program function.
	KindClosure
	// KindNative is a function implemented in Go.
	KindNative
	// KindBound is a bound function.
	KindBound
	// KindAccessorPair is a getter and setter pair stored as a property value.
	KindAccessorPair
	// KindError is an error object.
	KindError
	// KindDate is a Date.
	KindDate
	// KindBytes is a byte buffer or typed array.
	KindBytes
	// KindMap is a Map.
	KindMap
	// KindSet is a Set.
	KindSet
	// KindPromise is a promise.
	KindPromise
	// KindGenerator is a generator.
	KindGenerator
	// KindAsyncGenerator is an async generator.
	KindAsyncGenerator
	// KindIterHelper is an iterator helper.
	KindIterHelper
	// KindArrayIter is an array iterator.
	KindArrayIter
	// KindMapIter is a Map or Set iterator.
	KindMapIter
	// KindStrIter is a string iterator.
	KindStrIter
	// KindListIter is an iterator over a shared list of values.
	KindListIter
	// KindExoticIter is an iterator of an exotic object.
	KindExoticIter
	// KindAsyncFromSync is an async iterator that adapts a synchronous one.
	KindAsyncFromSync
	// KindNamespace is a module namespace object.
	KindNamespace
	// KindHostItems is an object whose missing keys are the host's.
	KindHostItems
	// KindExotic is an object whose indexed elements the host supplies.
	KindExotic
	// KindBigInt is a BigInt held in the heap.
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

// propIndexMin is the property count above which a [Props] keeps a hash index.
const propIndexMin = 8

// ---------- maps and sets ----------

// MapKeyKind discriminates [MapKey] variants.
type MapKeyKind uint8

// Map key kinds.
const (
	// MapKeyUndef is the key undefined.
	MapKeyUndef MapKeyKind = iota
	// MapKeyNull is the key null.
	MapKeyNull
	// MapKeyBool is the key of a boolean.
	MapKeyBool
	// MapKeyNum is the key of a number.
	MapKeyNum
	// MapKeyStr is the key of a string.
	MapKeyStr
	// MapKeyObj is the key of an object.
	MapKeyObj
	// MapKeySym is the key of a symbol.
	MapKeySym
)

// ---------- typed elements ----------

// ---------- object record ----------

// IterKind selects what a collection iterator yields.
type IterKind uint8

// Iterator kinds.
const (
	// IterValues yields the values.
	IterValues IterKind = iota
	// IterKeys yields the keys.
	IterKeys
	// IterEntries yields key and value pairs.
	IterEntries
)

// GenState is a generator's lifecycle state.
type GenState uint8

// Generator states.
const (
	// GenSuspended is a generator that is not running and has not finished.
	GenSuspended GenState = iota
	// GenRunning is a generator that is running.
	GenRunning
	// GenCompleted is a generator that has finished.
	GenCompleted
)

// PromiseState is a promise's settlement state.
type PromiseState uint8

// Promise states.
const (
	// PromisePending is a promise that is not settled.
	PromisePending PromiseState = iota
	// PromiseFulfilled is a promise that settled with a value.
	PromiseFulfilled
	// PromiseRejected is a promise that settled with a reason.
	PromiseRejected
)

// NativeFn is a function implemented in Go.
type NativeFn func(vm *VM, this Value, args []Value) (Value, error)

// ---------- heap ----------

// objBytes is the accounting charge for one object record.
const objBytes = 64

// ---------- operators and errors ----------

// ArithOp is a binary operator evaluated by [VM.Arith].
type ArithOp uint8

// Binary operators.
const (
	// ArithAdd is the + operator.
	ArithAdd ArithOp = iota
	// ArithSub is the - operator.
	ArithSub
	// ArithMul is the * operator.
	ArithMul
	// ArithDiv is the / operator.
	ArithDiv
	// ArithMod is the % operator.
	ArithMod
	// ArithLt is the < operator.
	ArithLt
	// ArithLe is the <= operator.
	ArithLe
	// ArithGt is the > operator.
	ArithGt
	// ArithGe is the >= operator.
	ArithGe
	// ArithStrictEq is the === operator.
	ArithStrictEq
	// ArithStrictNe is the !== operator.
	ArithStrictNe
)

// ErrorKind classifies a [ThrownError].
type ErrorKind uint8

// Error kinds.
const (
	// DiagThrown is a value thrown by the program.
	DiagThrown ErrorKind = iota
	// DiagTypeError is a TypeError.
	DiagTypeError
	// DiagRangeError is a RangeError.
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
	// SiteNone locates no operand.
	SiteNone Site = iota
	// SiteObject blames the object being read or written.
	SiteObject
	// SiteKey blames the property key.
	SiteKey
)

// unawaitedPromiseMsg explains a read from a promise that was not awaited.
const unawaitedPromiseMsg = "This value is an un-awaited Promise; await it first - e.g. `const result = await load(...)`."

// ---------- VM ----------

// ---------- constructors ----------

// ---------- internal helpers ----------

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
	// Skip the common prefix; strings that end together are equal, and the one
	// that ends first is smaller.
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
