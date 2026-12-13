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
	SymIterator      Atom = 0
	SymAsyncIterator Atom = 1
	SymToPrimitive   Atom = 2
	SymToStringTag   Atom = 3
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
	// growMin is the byte length from which a concatenation gets its own buffer.
	growMin = 64
	// arenaCap is the initial capacity of the short strings' shared buffer.
	arenaCap = 1024
)

// symbolNames are the texts of the well-known symbols, in atom order.
var symbolNames = [...]string{
	"Symbol(Symbol.iterator)",
	"Symbol(Symbol.asyncIterator)",
	"Symbol(Symbol.toPrimitive)",
	"Symbol(Symbol.toStringTag)",
}

// StrBuf describes one string in a Strings arena. The text itself lives in
// Strings.Bufs; StrBuf records how it is stored.
type StrBuf struct {
	// ASCII reports whether the text holds only ASCII bytes.
	ASCII bool
	// Builder reports that only one local slot holds this string, so
	// PushInPlace may append to it.
	Builder bool

	builtin bool   // made by built-in setup (AllocStatic, SetBuiltin)
	grow    uint32 // index into Strings.grow, or noGrow
	off     uint32 // byte offset in the grow buffer
	length  uint32 // byte length in the grow buffer
	wtf     uint32 // index into Strings.wtf for a carrier, or noWTF
}

// plainBuf returns the metadata of a string with text of its own.
func plainBuf(ascii bool) StrBuf {
	return StrBuf{ASCII: ascii, grow: noGrow, wtf: noWTF}
}

// IsWTF reports whether the text is a carrier backed by stored code units.
func (b StrBuf) IsWTF() bool { return b.wtf != noWTF }

// Grown reports whether the text is a range of a shared growable buffer.
func (b StrBuf) Grown() bool { return b.grow != noGrow }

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

// Fresh returns a copy of the shared base image, so strings and atoms it holds
// have the same IDs in every compile and run.
func Fresh() *Strings { return baseImage.Clone() }

// Clone returns a deep copy of st. Existing string texts are shared, as they
// are immutable; buffers that may still grow are copied.
func (st *Strings) Clone() *Strings {
	// Share immutable texts and copy every index table.
	st.sync()
	c := &Strings{
		Bufs:      append([]string(nil), st.Bufs...),
		meta:      append([]StrBuf(nil), st.meta...),
		arena:     st.arena,
		freeWTF:   append([]uint32(nil), st.freeWTF...),
		atomStr:   append([]StrID(nil), st.atomStr...),
		atomIndex: append([]uint32(nil), st.atomIndex...),
		index:     make(map[string]Atom, len(st.index)),
	}
	// Copy grow buffers so appends to the clone never touch the original.
	c.grow = make([]*stdstrings.Builder, len(st.grow))
	for i, g := range st.grow {
		nb := &stdstrings.Builder{}
		nb.Grow(g.Cap())
		nb.WriteString(g.String())
		c.grow[i] = nb
	}
	// Code units are never mutated in place, so the slices can be shared.
	c.wtf = append([][]uint16(nil), st.wtf...)
	for k, v := range st.index {
		c.index[k] = v
	}
	return c
}

// sync extends the metadata to cover strings appended to Bufs directly.
func (st *Strings) sync() {
	for i := len(st.meta); i < len(st.Bufs); i++ {
		st.meta = append(st.meta, plainBuf(IsASCII(st.Bufs[i])))
	}
}

// buf returns the metadata of id, which must be in range.
func (st *Strings) buf(id StrID) *StrBuf {
	if int(id) >= len(st.meta) {
		st.sync()
	}
	return &st.meta[id]
}

// valid reports whether id names a string in the arena.
func (st *Strings) valid(id StrID) bool { return int(id) < len(st.Bufs) }

// Buf returns the storage metadata of id, or a zero StrBuf if out of range.
func (st *Strings) Buf(id StrID) StrBuf {
	if !st.valid(id) {
		return StrBuf{}
	}
	return *st.buf(id)
}

// SetBuilder flags (or unflags) id as a builder that PushInPlace may extend.
func (st *Strings) SetBuilder(id StrID, on bool) {
	if st.valid(id) {
		st.buf(id).Builder = on
	}
}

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

// AllocStr allocates s, placing a short ASCII string at the end of the shared
// short strings' buffer so it costs no allocation of its own.
func (st *Strings) AllocStr(s string) StrID {
	// Long or non-ASCII text gets an entry of its own.
	if len(s) >= growMin || !IsASCII(s) {
		return st.Alloc(s)
	}
	g := st.ensureArena()
	start := st.grow[g].Len()
	st.grow[g].WriteString(s)
	return st.pushGrown(g, start, true)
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

// releaseWTF frees a carrier's code units slot for reuse.
func (st *Strings) releaseWTF(w uint32) {
	st.wtf[w] = nil
	st.freeWTF = append(st.freeWTF, w)
}

// AllocNum allocates the JavaScript text of n at the end of the shared short
// strings' buffer.
func (st *Strings) AllocNum(n float64) StrID {
	g := st.ensureArena()
	start := st.grow[g].Len()
	WriteNum(st.grow[g], n)
	return st.pushGrown(g, start, true)
}

// IsWTF reports whether string id is a carrier backed by UTF-16 code units.
// It returns false for an out-of-range id.
func (st *Strings) IsWTF(id StrID) bool {
	return st.valid(id) && st.buf(id).IsWTF()
}

// Get returns the string for id, or "" if out of range.
func (st *Strings) Get(id StrID) string {
	if !st.valid(id) {
		return ""
	}
	return st.Bufs[id]
}

// ByteLen returns the length of id's text in bytes.
func (st *Strings) ByteLen(id StrID) int { return len(st.Get(id)) }

// ensureArena returns the short strings' shared buffer, made on first use.
func (st *Strings) ensureArena() int {
	if st.arena == noGrow {
		st.arena = uint32(st.newGrow(arenaCap))
	}
	return int(st.arena)
}

// newGrow starts a shared buffer with room for capacity bytes.
func (st *Strings) newGrow(capacity int) int {
	b := &stdstrings.Builder{}
	b.Grow(capacity)
	st.grow = append(st.grow, b)
	return len(st.grow) - 1
}

// pushGrown records the text of buffer g from byte start on as a new string.
func (st *Strings) pushGrown(g, start int, ascii bool) StrID {
	text := st.grow[g].String()[start:]
	id := st.push(text, ascii)
	m := &st.meta[id]
	m.grow, m.off, m.length = uint32(g), uint32(start), uint32(len(text))
	return id
}

// endsBuffer reports whether id's text is the tail of its grow buffer, so
// appending to that buffer extends id.
func (st *Strings) endsBuffer(id StrID) bool {
	m := st.buf(id)
	return m.grow != noGrow && st.grow[m.grow].Len() == int(m.off+m.length)
}

// AppendsInPlace reports whether a concatenation starting with first extends
// first's buffer, copying only the remaining parts.
func (st *Strings) AppendsInPlace(first StrID) bool {
	return st.valid(first) && st.endsBuffer(first)
}

// ConcatNum joins a short non-carrier string with the text of n ("k" + i, or
// i + "k" when numFirst), writing the number straight into the shared buffer.
// It reports false for a string it does not take, which Concat joins instead.
func (st *Strings) ConcatNum(id StrID, n float64, numFirst bool) (StrID, bool) {
	if !st.valid(id) || st.IsWTF(id) || st.ByteLen(id)+24 >= growMin {
		return 0, false
	}
	ascii := st.buf(id).ASCII
	g := st.ensureArena()
	b := st.grow[g]
	start := b.Len()
	// Copy the operand text before reading b again: id may live in b itself.
	text := st.Bufs[id]
	if !numFirst {
		b.WriteString(text)
	}
	WriteNum(b, n)
	if numFirst {
		b.WriteString(text)
	}
	return st.pushGrown(g, start, ascii), true
}

// Concat returns the concatenation of parts. When the first part ends its
// buffer, the result extends that buffer; otherwise a long result starts a
// buffer of its own and a short one goes in the shared short strings' buffer.
// An empty parts list yields a new empty string.
func (st *Strings) Concat(parts []StrID) StrID {
	if len(parts) == 0 {
		return st.AllocStatic("")
	}

	// Measure the result and look for carriers, which take the slow path.
	total, ascii, wtf := 0, true, false
	for _, p := range parts {
		total += st.ByteLen(p)
		if st.valid(p) && !st.buf(p).ASCII {
			ascii = false
			wtf = wtf || st.buf(p).IsWTF()
		}
	}
	if wtf {
		return st.concatWTF(parts, total)
	}

	// Pick the buffer the result is written to and where it starts.
	var g, start int
	rest := parts
	switch first := parts[0]; {
	case st.valid(first) && st.endsBuffer(first):
		m := st.buf(first)
		g, start, rest = int(m.grow), int(m.off), parts[1:]
	case total >= growMin:
		g = st.newGrow(total * 2)
	default:
		g = st.ensureArena()
		start = st.grow[g].Len()
	}
	for _, p := range rest {
		st.grow[g].WriteString(st.Get(p))
	}
	return st.pushGrown(g, start, ascii)
}

// concatWTF joins parts when at least one is a carrier. The joined text is
// decoded afresh, so a high and a low surrogate that meet become one character.
func (st *Strings) concatWTF(parts []StrID, total int) StrID {
	var out stdstrings.Builder
	out.Grow(total)
	for _, p := range parts {
		out.WriteString(st.Get(p))
	}
	return st.Alloc(out.String())
}

// PushInPlace appends b to builder string a itself. Use it only for a string
// nothing else can observe; strings made from a earlier keep their text.
func (st *Strings) PushInPlace(a, b StrID) {
	if !st.valid(a) || !st.valid(b) {
		return
	}
	am, bm := st.buf(a), st.buf(b)
	if am.IsWTF() || bm.IsWTF() {
		st.pushWTF(a, b)
		return
	}
	tail := st.Bufs[b]
	bASCII := bm.ASCII

	// Move a into a buffer of its own unless it already ends a private one:
	// the shared short strings' buffer must not be extended by a builder.
	if am.grow == noGrow || am.grow == st.arena || !st.endsBuffer(a) {
		cur := st.Bufs[a]
		g := st.newGrow(2 * (len(cur) + len(tail)))
		st.grow[g].WriteString(cur)
		am.grow, am.off, am.length = uint32(g), 0, uint32(len(cur))
	}

	// Extend the buffer and widen a's range over the new bytes.
	g := st.grow[am.grow]
	g.WriteString(tail)
	am.length = uint32(g.Len()) - am.off
	am.ASCII = am.ASCII && bASCII
	st.Bufs[a] = g.String()[am.off:]
}

// pushWTF is PushInPlace with a carrier: the joined text is decoded afresh
// into a's entry, which keeps its builder flag.
func (st *Strings) pushWTF(a, b StrID) {
	am := st.buf(a)
	if am.IsWTF() {
		st.releaseWTF(am.wtf)
	}
	units := append(UnitsOf(st.Bufs[a]), UnitsOf(st.Bufs[b])...)
	text := FromUnits(units)
	entry := plainBuf(IsASCII(text))
	entry.Builder = am.Builder
	if HasMark(text) {
		entry.ASCII = false
		entry.wtf = st.storeWTF(units)
	}
	*am = entry
	st.Bufs[a] = text
}

// Sref returns a borrowed view of id for code-unit arithmetic. An out-of-range
// id yields an empty view.
func (st *Strings) Sref(id StrID) StrRef {
	if !st.valid(id) {
		return StrRef{ASCII: true}
	}
	m := st.buf(id)
	r := StrRef{S: st.Bufs[id], ASCII: m.ASCII}
	if m.IsWTF() {
		r.Units = st.wtf[m.wtf]
	}
	return r
}

// SRef is an alias of Sref.
func (st *Strings) SRef(id StrID) StrRef { return st.Sref(id) }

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

// InternStatic interns a built-in name, allocating it with AllocStatic.
func (st *Strings) InternStatic(s string) Atom {
	if a, ok := st.index[s]; ok {
		return a
	}
	return st.insertAtom(s, st.AllocStatic(s))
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

// Lookup returns the atom for s if one was ever made.
func (st *Strings) Lookup(s string) (Atom, bool) {
	a, ok := st.index[s]
	return a, ok
}

// insertAtom records a new atom for text backed by string id.
func (st *Strings) insertAtom(text string, id StrID) Atom {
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

// Index returns the canonical array index atom a names, if it is one.
func (st *Strings) Index(a Atom) (uint32, bool) {
	if int(a) >= len(st.atomIndex) || st.atomIndex[a] == noIndex {
		return 0, false
	}
	return st.atomIndex[a], true
}

// Counts returns the total number of string buffers and interned atoms.
func (st *Strings) Counts() (bufs, atoms int) {
	return len(st.Bufs), len(st.atomStr)
}

// Len returns the number of interned strings.
func (st *Strings) Len() int {
	return len(st.atomStr)
}

// LiveLen returns the number of live string slots. This arena never frees
// strings, so it equals the number of strings allocated.
func (st *Strings) LiveLen() int { return len(st.Bufs) }

// IsBuiltin reports whether built-in setup made string id.
func (st *Strings) IsBuiltin(id StrID) bool {
	return st.valid(id) && st.buf(id).builtin
}

// SetBuiltin notes that built-in setup made string id, giving it text of its
// own first if it is a range of a shared buffer.
func (st *Strings) SetBuiltin(id StrID) {
	if !st.valid(id) {
		return
	}
	m := st.buf(id)
	if m.grow != noGrow {
		st.Bufs[id] = stdstrings.Clone(st.Bufs[id])
		m.grow, m.off, m.length = noGrow, 0, 0
	}
	m.builtin = true
}
