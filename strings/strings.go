// Package strings implements the per-run string arena and the property-key
// interner.
//
// Strings live for the whole run, so a string value is just a StrID. They are
// immutable, except that a string flagged as a builder (held by a single local
// slot, as in "s += x") may grow in place through PushInPlace.
//
// Concatenation results are ranges of shared growable buffers: a long one
// starts a buffer of its own, a short one goes at the end of the buffer all
// short results share. Appending to the string that ends its buffer extends
// that buffer, so "s = s + x" in a loop costs amortized linear time while every
// earlier s keeps its text. Buffers are strings.Builder values, which never
// rewrite bytes already written, so every string handed out stays a valid,
// zero-copy view no matter how the buffer grows later.
//
// A string that is not well-formed UTF-16 keeps its code units next to a
// carrier text (see FromUnits); code that works on code units reads them
// through StrRef.
package strings

import (
	"math"
	stdstrings "strings"
)

// StrID identifies a string buffer stored in a Strings arena.
type StrID uint32

// StrId is an alias of StrID for callers using mixed-case naming.
type StrId = StrID

// Atom uniquely identifies an interned string within a Strings table.
type Atom uint32

// Well-known symbol atoms pre-populated in the shared base image. They are the
// only symbols, and every atom up to SymLast is one.
const (
	// SymIterator is the atom of Symbol.iterator.
	SymIterator Atom = 0
	// SymAsyncIterator is the atom of Symbol.asyncIterator.
	SymAsyncIterator Atom = 1
	// SymToPrimitive is the atom of Symbol.toPrimitive.
	SymToPrimitive Atom = 2
	// SymToStringTag is the atom of Symbol.toStringTag.
	SymToStringTag Atom = 3
	// SymLast is the last well-known symbol atom.
	SymLast Atom = SymToStringTag
)

// NoAtom is the StrID recorded for a freed (or restored-as-freed) atom slot.
const NoAtom StrID = math.MaxUint32

// Sentinels and tuning knobs for the arena.
const (
	// noGrow marks a string that is not a range of a shared grow buffer.
	noGrow uint32 = math.MaxUint32
	// noWTF marks a string with no stored UTF-16 code units.
	noWTF uint32 = math.MaxUint32
	// noIndex marks an atom that is not a canonical array index.
	noIndex uint32 = math.MaxUint32
)

// symbolNames are the texts of the well-known symbols, in atom order.
var symbolNames = [...]string{
	"Symbol(Symbol.iterator)",
	"Symbol(Symbol.asyncIterator)",
	"Symbol(Symbol.toPrimitive)",
	"Symbol(Symbol.toStringTag)",
}

// plainBuf returns the metadata of a string with text of its own.
func plainBuf(ascii bool) StrBuf {
	return StrBuf{ASCII: ascii, grow: noGrow, wtf: noWTF}
}

// Strings interns strings to compact Atom handles while preserving insertion
// order, and stores every run string by StrID.
type Strings struct {
	// Bufs holds the text of every string, indexed by StrID.
	Bufs []string

	meta      []StrBuf              // storage metadata, parallel to Bufs
	grow      []*stdstrings.Builder // shared growable buffers
	arena     uint32                // grow index short strings share, or noGrow
	wtf       [][]uint16            // code units of carrier strings
	freeWTF   []uint32              // released wtf slots awaiting reuse
	atomStr   []StrID               // StrID of each atom
	atomIndex []uint32              // canonical array index of each atom, or noIndex
	index     map[string]Atom       // atom of each interned text
}

// baseImage is the table every compile starts from (see Fresh) and that
// ModuleStrings layers its delta over.
var baseImage = NewStrings()

// New creates an empty interned string table with no atoms at all.
func New() *Strings {
	return &Strings{
		arena: noGrow,
		index: make(map[string]Atom),
	}
}

// NewStrings creates a table whose first atoms are the well-known symbols.
// Their texts are not in the intern map, so no string key ever reaches them.
func NewStrings() *Strings {
	s := New()
	for _, name := range symbolNames {
		id := s.AllocStatic(name)
		s.atomStr = append(s.atomStr, id)
		s.atomIndex = append(s.atomIndex, noIndex)
	}
	return s
}

// sync extends the metadata to cover strings appended to Bufs directly.
func (st *Strings) sync() {
	for i := len(st.meta); i < len(st.Bufs); i++ {
		st.meta = append(st.meta, plainBuf(IsASCII(st.Bufs[i])))
	}
}

// valid reports whether id names a string in the arena.
func (st *Strings) valid(id StrID) bool { return int(id) < len(st.Bufs) }

// push appends a string with text of its own.
func (st *Strings) push(text string, ascii bool) StrID {
	// Catch up metadata first so the new entry lands at the same index in both.
	st.sync()
	id := StrID(len(st.Bufs))
	st.Bufs = append(st.Bufs, text)
	st.meta = append(st.meta, plainBuf(ascii))
	return id
}

// Alloc appends s to the string buffer arena and returns its StrID. Text that
// holds Mark is decoded and re-encoded, so it is stored as a canonical carrier.
func (st *Strings) Alloc(s string) StrID {
	if IsASCII(s) {
		return st.push(s, true)
	}
	if HasMark(s) {
		return st.AllocUnits(UnitsOf(s))
	}
	return st.push(s, false)
}

// AllocStatic allocates a built-in string. It is stored as given and flagged
// as built-in (see IsBuiltin).
func (st *Strings) AllocStatic(s string) StrID {
	id := st.push(s, IsASCII(s))
	st.meta[id].builtin = true
	return id
}

// AllocUnits allocates a string of UTF-16 code units, which may hold lone
// surrogates. Well-formed units become plain text; others become a carrier
// that keeps a copy of the units.
func (st *Strings) AllocUnits(units []uint16) StrID {
	// Allocate plain text directly, or store a carrier string with its code units
	// kept aside.
	text := FromUnits(units)
	if !HasMark(text) {
		return st.push(text, IsASCII(text))
	}
	id := st.push(text, false)
	st.meta[id].wtf = st.storeWTF(units)
	return id
}

// storeWTF saves a copy of units, reusing a released slot when one is free.
func (st *Strings) storeWTF(units []uint16) uint32 {
	cp := append([]uint16(nil), units...)
	if n := len(st.freeWTF); n > 0 {
		w := st.freeWTF[n-1]
		st.freeWTF = st.freeWTF[:n-1]
		st.wtf[w] = cp
		return w
	}
	st.wtf = append(st.wtf, cp)
	return uint32(len(st.wtf) - 1)
}

// Get returns the string for id, or "" if out of range.
func (st *Strings) Get(id StrID) string {
	if !st.valid(id) {
		return ""
	}
	return st.Bufs[id]
}

// Intern returns the Atom for s, inserting it if not already present. Text
// holding Mark is keyed by the canonical carrier it is stored as.
func (st *Strings) Intern(s string) Atom {
	// Return existing atom if already interned.
	if a, ok := st.index[s]; ok {
		return a
	}
	if HasMark(s) {
		return st.InternID(st.Alloc(s))
	}

	// Allocate a new string buffer and atom at the end of the table.
	return st.insertAtom(s, st.Alloc(s))
}

// InternID returns the atom for the text of string id, making id the atom's
// string if the text was not interned yet.
func (st *Strings) InternID(id StrID) Atom {
	text := st.Get(id)
	if a, ok := st.index[text]; ok {
		return a
	}
	return st.insertAtom(text, id)
}

// insertAtom records a new atom for text backed by string id.
func (st *Strings) insertAtom(text string, id StrID) Atom {
	// Create the index on first use and register the new atom.
	if st.index == nil {
		st.index = make(map[string]Atom)
	}
	a := Atom(len(st.atomStr))
	st.atomStr = append(st.atomStr, id)
	idx, ok := IndexOfKey(text)
	if !ok {
		idx = noIndex
	}
	st.atomIndex = append(st.atomIndex, idx)
	st.index[text] = a
	return a
}

// AtomStr returns the StrID backing Atom a, or 0 if out of range.
func (st *Strings) AtomStr(a Atom) StrID {
	if int(a) >= len(st.atomStr) {
		return 0
	}
	return st.atomStr[a]
}

// Text returns the string corresponding to Atom a, or "" if out of range.
func (st *Strings) Text(a Atom) string {
	if int(a) >= len(st.atomStr) {
		return ""
	}
	return st.Get(st.atomStr[a])
}

// Counts returns the total number of string buffers and interned atoms.
func (st *Strings) Counts() (bufs, atoms int) {
	return len(st.Bufs), len(st.atomStr)
}
