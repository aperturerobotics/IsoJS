package vm

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

// LoneSurrogateMark is the U+10FFFF sentinel prefix used to encode lone UTF-16
// surrogates inside valid UTF-8 strings. A literal U+10FFFF is doubled.
const LoneSurrogateMark = '\U0010FFFF'

// HasMark reports whether s contains the lone-surrogate sentinel U+10FFFF.
//
// It looks for the mark's lead byte 0xF4 first, which only code points from
// U+100000 up start with, so text without one takes a single IndexByte scan
// instead of a rune search.
func HasMark(s string) bool {
	i := strings.IndexByte(s, 0xF4)
	return i >= 0 && strings.Contains(s[i:], string(LoneSurrogateMark))
}

// UnitsOf decodes a string that may contain U+10FFFF lone-surrogate markers
// into its UTF-16 code unit sequence. A rune takes at least as many bytes
// as units, so the result is allocated once at len(s) units. The empty
// string has no units and gives nil.
func UnitsOf(s string) []uint16 {
	// The empty string allocates nothing.
	if s == "" {
		return nil
	}

	// Widen the leading ASCII run byte by byte, which is the whole of most
	// text.
	out := make([]uint16, len(s))
	i := 0
	for ; i < len(s) && s[i] < utf8.RuneSelf; i++ {
		out[i] = uint16(s[i])
	}
	out = out[:i]

	// Walk the rest as UTF-8 runes, expanding marked lone surrogates and
	// doubled marks.
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		if r == LoneSurrogateMark && i < len(s) {
			next, nsize := utf8.DecodeRuneInString(s[i:])
			if next == LoneSurrogateMark {
				i += nsize
				out = utf16.AppendRune(out, LoneSurrogateMark)
				continue
			}
			if next >= 0xE000 && next <= 0xE7FF {
				i += nsize
				out = append(out, uint16(0xD800+(next-0xE000)))
				continue
			}
		}
		out = utf16.AppendRune(out, r)
	}
	return out
}

// CompareUnits orders VM texts a and b by their UTF-16 code units, as
// slices.Compare(UnitsOf(a), UnitsOf(b)) does, without decoding either.
// Equal bytes decode to equal units, so the first differing byte decides:
// ASCII in both, or text without a lone surrogate mark, settles the order
// from the characters there; only marked text takes the full decode. It
// reads each string once and allocates only on that fallback.
func CompareUnits(a, b string) int {
	// Find the first differing byte. An ASCII byte there starts a unit in
	// both, after an identical run of units.
	n := min(len(a), len(b))
	d := 0
	for d < n && a[d] == b[d] {
		d++
	}
	switch {
	case d == len(a) && d == len(b):
		return 0
	case d < n && a[d] < utf8.RuneSelf && b[d] < utf8.RuneSelf:
		return cmp.Compare(a[d], b[d])
	case HasMark(a) || HasMark(b):
		return slices.Compare(UnitsOf(a), UnitsOf(b))
	}

	// Without marks a shorter prefix sorts first; otherwise compare the
	// characters holding byte d by their unit pairs.
	switch {
	case d == len(a):
		return -1
	case d == len(b):
		return 1
	}
	start := d
	for start > 0 && !utf8.RuneStart(a[start]) {
		start--
	}
	ra, na := utf8.DecodeRuneInString(a[start:])
	rb, nb := utf8.DecodeRuneInString(b[start:])
	if ra == utf8.RuneError || rb == utf8.RuneError || start+na <= d || start+nb <= d {
		// Invalid bytes decode one replacement unit each; walk them all.
		return slices.Compare(UnitsOf(a), UnitsOf(b))
	}
	return cmp.Compare(unitKey(ra), unitKey(rb))
}

// unitKey returns r's UTF-16 units as one number that orders as the units
// do: the first unit high, the second (zero for one unit) low.
func unitKey(r rune) uint32 {
	if r < 0x10000 {
		return uint32(r) << 16
	}
	r -= 0x10000
	return uint32(0xD800+r>>10)<<16 | uint32(0xDC00+r&0x3FF)
}

// EncodeLoneSurrogate encodes a lone UTF-16 surrogate code unit (0xD800..0xDFFF)
// into the internal UTF-8 mark representation.
func EncodeLoneSurrogate(unit uint16) string {
	return string([]rune{LoneSurrogateMark, rune(0xE000 + (unit - 0xD800))})
}

// DecodeUTF16Strict converts UTF-16 code units to a valid UTF-8 string, returning
// false if any lone surrogate is present.
func DecodeUTF16Strict(units []uint16) (string, bool) {
	// Preallocate builder and validate surrogate pairs strictly.
	var b strings.Builder
	b.Grow(len(units))

	// Validate surrogate pairs and reject any unpaired high or low surrogate.
	for i := 0; i < len(units); i++ {
		u := units[i]
		if u >= 0xD800 && u <= 0xDBFF {
			if i+1 >= len(units) {
				return "", false
			}
			lo := units[i+1]
			if lo < 0xDC00 || lo > 0xDFFF {
				return "", false
			}
			b.WriteRune(utf16.DecodeRune(rune(u), rune(lo)))
			i++
		} else if u >= 0xDC00 && u <= 0xDFFF {
			return "", false
		} else {
			b.WriteRune(rune(u))
		}
	}
	return b.String(), true
}

// Strings manages interned atoms and allocated string buffers for a VM.
type Strings struct {
	// bufs holds every string buffer, flat or rope, indexed by StrID.
	// Fixed-chunk storage indexes in one pointer load without copying on growth.
	bufs fixedChunkList[StrEntry]
	// AtomStrs maps each atom to the StrID holding its text.
	AtomStrs []StrID
	// Interned maps interned text to its atom, leaving out the symbol atoms.
	Interned map[string]Atom
	// baseInterned is a read-only intern map shared with a cloned template,
	// checked on lookup so Clone skips copying the built-in atom map.
	baseInterned map[string]Atom
	// sealedChunks counts leading full bufs chunks whose entries are flat,
	// measured, marked code, and below baseStrs, so Clone shares them read-only.
	sealedChunks int
	// cloned is nonzero once Clone has shared Interned as another VM's
	// baseInterned, telling Intern to detach before mutating this table.
	cloned uint32
	// textBlock is the byte block short concatenations carve their text
	// from; see shortText.
	textBlock []byte
	// lastUnits holds the decoded units of the last text that is not ASCII
	// unitAt read, so a loop over one such string decodes it once.
	lastUnits unitsCache
	// matchUnits holds the units of the last regular expression subject,
	// so a loop of exec over one long string decodes it once. It is apart
	// from lastUnits so a match on a short token inside a loop over a long
	// string's units does not evict that string's units.
	matchUnits unitsCache
	// ext is the buffer of the one extensible string, extID, whose text is
	// all of ext when hasExt is set: the last rope flattened, or the last
	// string extended. ConcatPair appends to it in place, writing only past
	// the text's length, which no other string's text covers, so every
	// string made from the buffer keeps its bytes. A += loop that reads its
	// string as it grows then copies each byte a constant number of times
	// and keeps one buffer, where flattening a new rope each round copied
	// and kept the whole text every time.
	ext    []byte
	extID  StrID
	hasExt bool
	// free holds the string slots the last sweep found unreached, cleared,
	// lowest id last.
	free []StrID
	// hole is the zeroed chunk that a restored table holds in place of every
	// chunk with no string in it, or nil. Its slots are neither in use nor on
	// free, so nothing writes to them; holes counts them. A session that made
	// millions of strings before its save then takes a slice header for each
	// chunkLen of them.
	hole  *[chunkLen]StrEntry
	holes int
	// clockBase is the sweeps' total growth of free, so clock counts every
	// buffer push has handed out.
	clockBase uint64
	// typeofAtoms caches the atom of each typeof result, indexed by
	// typeofKind, for typeofValue. Zero, a symbol's atom, marks a result not
	// interned yet; no atom leaves Interned, so an entry stays valid. A
	// cloned or restored table starts empty and fills again.
	typeofAtoms [typeofCount]Atom
	// keyAtoms caches, by StrID modulo its size, the atom a flat string's
	// text is interned as, for keyAtom. An entry holds its StrID plus one,
	// zero when empty. It stays valid while its string lives, since an
	// entry's text never changes and no atom leaves Interned; a sweep or a
	// ruin that frees the string drops it in dropStringCaches. It holds no
	// pointers, so the collector skips it.
	keyAtoms [keyAtomSlots]keyAtomEntry
	// indexAtoms holds one bit per atom, set when the atom's text is a
	// canonical array index, so AtomIndex skips the text of every other
	// key. noteAtom sets it when an atom is made, and an atom's text never
	// changes; words past its length read as zero, so it grows only for an
	// index atom.
	indexAtoms []uint64
	// dynSym marks dynamically allocated symbol atoms (Symbol.for / Symbol()).
	dynSym map[Atom]bool
	// symReg maps global symbol registry keys to their symbol atom (Symbol.for).
	symReg map[string]Atom
	// symKey maps registered symbol atoms back to their key (Symbol.keyFor).
	symKey map[Atom]string
}

// keyAtomSlots is the size of Strings.keyAtoms, a power of two: enough for
// the keys of the records a loop reads by name.
const keyAtomSlots = 256

// keyAtomEntry is one Strings.keyAtoms slot: a string, as its StrID plus
// one, and the atom its text is interned as.
type keyAtomEntry struct {
	id StrID
	a  Atom
}

// Live returns how many string slots are in use: every slot but the free
// ones and those in holes.
func (st *Strings) Live() int { return st.bufs.Len() - len(st.free) - st.holes }

// inHole reports whether slot i lies in a hole.
func (st *Strings) inHole(i int) bool {
	return st.holes > 0 && st.bufs.chunks[i>>chunkBits] == st.hole
}

// openSlots gives the empty table n zeroed slots, for a restore. used has a
// bit set for each slot the caller fills, slot n-1 among them. A whole chunk
// of others becomes a hole and the rest go on the free list, highest first as
// sweep leaves them.
func (st *Strings) openSlots(n int, used []uint64) {
	// Open every chunk, sharing one among those with no used slot.
	const words = chunkLen / 64
	for start := 0; start < n; start += chunkLen {
		w := start / 64
		if start+chunkLen <= n && liveCount(used[w:w+words]) == 0 {
			if st.hole == nil {
				st.hole = new([chunkLen]StrEntry)
			}
			st.bufs.chunks = append(st.bufs.chunks, st.hole)
			st.holes += chunkLen
			continue
		}
		st.bufs.addChunk()
	}
	st.bufs.n = n

	// List the free slots.
	st.free = make([]StrID, 0, n-st.holes-liveCount(used))
	forDead(used, n, func(i int) {
		if !st.inHole(i) {
			st.free = append(st.free, StrID(i))
		}
	})
}

// clock returns the buffers push has handed out, the collector's
// allocation clock for strings, derived as Heap.clock is.
func (st *Strings) clock() uint64 { return st.clockBase + uint64(st.Live()) }

const (
	// shortTextMax is the longest text shortText carves from a block.
	shortTextMax = 64
	// textBlockSize is the size of each block shortText carves from.
	textBlockSize = 4096
)

// shortText returns n writable bytes for the text of a new string, n > 0.
// Text up to shortTextMax bytes is carved from a shared block, one bump
// instead of one allocation, as psychoscript keeps short strings in shared
// buffers. The block lives while any string carved from it does, so the
// heap never reclaims it piecemeal; a collector that frees strings must
// copy a block's survivors out, as the reference's sweep does with
// retired buffers. Reslicing textBlock over itself stores no pointer, so a
// carve pays no write barrier until a new block is made. The caller fills
// the bytes before making a string of them and never writes them again.
func (st *Strings) shortText(n int) []byte {
	// Longer text gets its own allocation.
	if n > shortTextMax {
		return make([]byte, n)
	}

	// Carve from the block's unused rest, opening a new block when it
	// lacks room.
	start := len(st.textBlock)
	if start+n > cap(st.textBlock) {
		st.textBlock, start = make([]byte, 0, textBlockSize), 0
	}
	st.textBlock = st.textBlock[:start+n]
	return st.textBlock[start : start+n : start+n]
}

// typeofCache returns the table of typeof result atoms, indexed by
// typeofKind, where zero marks a result not yet interned. It lives here
// because a snapshot restore replaces the string table and with it every
// atom the cache could hold.
func (st *Strings) typeofCache() *[typeofCount]Atom {
	return &st.typeofAtoms
}

// The well-known symbols are the only symbols, as in psychoscript's
// strings.rs. Each owns one of the first atoms, whose text is its description
// but which Intern never returns, so no string key reaches a symbol key.
const (
	// SymIterator is the key atom of Symbol.iterator.
	SymIterator Atom = iota
	// SymAsyncIterator is the key atom of Symbol.asyncIterator.
	SymAsyncIterator
	// SymToPrimitive is the key atom of Symbol.toPrimitive.
	SymToPrimitive
	// SymToStringTag is the key atom of Symbol.toStringTag.
	SymToStringTag
	// SymLast is the last symbol atom: every atom up to it is a symbol.
	SymLast = SymToStringTag
)

// symbolNames are the descriptions of the symbol atoms, in atom order.
var symbolNames = [...]string{
	"Symbol.iterator",
	"Symbol.asyncIterator",
	"Symbol.toPrimitive",
	"Symbol.toStringTag",
}

// internedHint sizes a new table's Interned map: installing the engine's
// built-ins interns about 490 names, so the map never rehashes on the way.
const internedHint = 512

// NewStrings initializes a string table holding only the symbol atoms.
func NewStrings() Strings {
	st := Strings{Interned: make(map[string]Atom, internedHint)}
	st.reserveSymbols()
	return st
}

// reserveSymbols gives an empty table its symbol atoms, outside Interned.
func (st *Strings) reserveSymbols() {
	for _, name := range symbolNames {
		st.AtomStrs = append(st.AtomStrs, st.pushLeaf(name, false, 0))
	}
}

// IsSymbolAtom reports whether a is a well-known symbol's key atom.
func IsSymbolAtom(a Atom) bool { return a <= SymLast }

// IsSymbol reports whether a is a well-known or dynamically allocated symbol atom.
func (st *Strings) IsSymbol(a Atom) bool {
	return a <= SymLast || (st.dynSym != nil && st.dynSym[a])
}

// NewSymbol allocates a fresh symbol atom with description desc outside Interned.
func (st *Strings) NewSymbol(desc string) Atom {
	a := Atom(len(st.AtomStrs))
	st.AtomStrs = append(st.AtomStrs, st.pushLeaf(desc, false, 0))
	st.markSymbol(a)
	return a
}

// markSymbol records that atom a is a symbol the program made.
func (st *Strings) markSymbol(a Atom) {
	if st.dynSym == nil {
		st.dynSym = make(map[Atom]bool)
	}
	st.dynSym[a] = true
}

// shareSymbol makes symbol a the one Symbol.for returns for key.
func (st *Strings) shareSymbol(key string, a Atom) {
	if st.symReg == nil {
		st.symReg = make(map[string]Atom)
		st.symKey = make(map[Atom]string)
	}
	st.symReg[key] = a
	st.symKey[a] = key
}

// SymbolFor returns the shared symbol atom for key in this VM's symbol registry.
func (st *Strings) SymbolFor(key string) Atom {
	if a, ok := st.symReg[key]; ok {
		return a
	}
	a := st.NewSymbol(key)
	st.shareSymbol(key, a)
	return a
}

// KeyForSymbol returns the registry key for a Symbol.for symbol, if any.
func (st *Strings) KeyForSymbol(a Atom) (string, bool) {
	if st.symKey == nil {
		return "", false
	}
	k, ok := st.symKey[a]
	return k, ok
}

// lookupInterned checks the mutable intern map and any shared template base.
func (st *Strings) lookupInterned(s string) (Atom, bool) {
	if a, ok := st.Interned[s]; ok {
		return a, true
	}
	if st.baseInterned != nil {
		a, ok := st.baseInterned[s]
		return a, ok
	}
	return 0, false
}

// detachClonedInterned isolates st.Interned before writing when a clone shares it.
func (st *Strings) detachClonedInterned() {
	if st.baseInterned == nil {
		st.baseInterned = st.Interned
		st.Interned = make(map[string]Atom)
	} else {
		cp := make(map[string]Atom, len(st.Interned)+1)
		for k, v := range st.Interned {
			cp[k] = v
		}
		st.Interned = cp
	}
	atomic.StoreUint32(&st.cloned, 0)
}

// sealBuiltins measures and marks all leading full chunks below baseStrs as
// immutable code strings so Clone can share those chunks read-only.
func (st *Strings) sealBuiltins() {
	// Seal leading full flat chunks so Clone shares them read-only.
	if st.holes != 0 || st.sealedChunks > 0 {
		return
	}
	full := st.bufs.Len() >> chunkBits
	if full == 0 {
		return
	}
	for ci := range full {
		ch := st.bufs.chunks[ci]
		for j := range chunkLen {
			e := &ch[j]
			if e.isRope() {
				st.sealedChunks = ci
				return
			}
			measured(e)
			if !e.isCode() {
				e.setCode()
			}
		}
	}
	st.sealedChunks = full
}

// unshareSealedChunks copies any shared read-only chunks before destructive
// debug ruin overwrites string slots in place.
func (st *Strings) unshareSealedChunks() {
	// Copy shared read-only chunks into private storage before ruin writes.
	if st.sealedChunks == 0 {
		return
	}
	n := min(st.sealedChunks, len(st.bufs.chunks))
	block := make([][chunkLen]StrEntry, n)
	for i := range n {
		block[i] = *st.bufs.chunks[i]
		st.bufs.chunks[i] = &block[i]
	}
	st.sealedChunks = 0
}

// Intern returns the Atom for s, allocating a new string entry if needed.
func (st *Strings) Intern(s string) Atom {
	// Join marked surrogate halves so equal text has one spelling.
	s = pairMarks(s)

	// Return the existing atom if this string was already interned.
	if a, ok := st.lookupInterned(s); ok {
		return a
	}
	if atomic.LoadUint32(&st.cloned) != 0 {
		st.detachClonedInterned()
	} else if st.Interned == nil {
		st.Interned = make(map[string]Atom)
	}
	sid := st.pushLeaf(s, false, 0)
	a := Atom(len(st.AtomStrs))
	st.AtomStrs = append(st.AtomStrs, sid)
	st.Interned[s] = a
	st.noteAtom(a, s)
	return a
}

// noteAtom records in indexAtoms whether new atom a, with text s, is an
// array index. Only a text starting with a digit is parsed.
func (st *Strings) noteAtom(a Atom, s string) {
	// Most names start with a letter and are no index.
	if s == "" || s[0] < '0' || s[0] > '9' {
		return
	}
	if _, ok := arrayIndex(s); !ok {
		return
	}

	// Grow the bitset to the atom's word and set its bit.
	w := int(a >> 6)
	if w >= len(st.indexAtoms) {
		st.indexAtoms = append(st.indexAtoms, make([]uint64, w+1-len(st.indexAtoms))...)
	}
	st.indexAtoms[w] |= 1 << (a & 63)
}

// AtomIndex returns the array index atom a names, with ok false when its
// text is not a canonical array index, as for every symbol atom. Only an
// index atom fetches its text.
func (st *Strings) AtomIndex(a Atom) (int, bool) {
	// A clear bit answers without the text.
	w := int(a >> 6)
	if w >= len(st.indexAtoms) || st.indexAtoms[w]&(1<<(a&63)) == 0 {
		return 0, false
	}
	return arrayIndex(st.Text(a))
}

// InternCode is Intern for a name in a program's source, whose text the
// heap measure counts nothing for.
func (st *Strings) InternCode(s string) Atom {
	a := st.Intern(s)
	if e := st.bufs.At(int(st.AtomStrs[a])); !e.isCode() {
		e.setCode()
	}
	return a
}

// Lookup returns the Atom for s when s is already interned, allocating
// nothing.
func (st *Strings) Lookup(s string) (Atom, bool) {
	return st.lookupInterned(pairMarks(s))
}

// LookupIndex returns the Atom for the decimal text of idx, which must not
// be negative, when it is already interned. It formats into a stack buffer
// and indexes the map with the bytes, which allocates nothing; decimal
// digits never need pairMarks.
func (st *Strings) LookupIndex(idx int) (Atom, bool) {
	// Format the index on the stack and check both intern maps.
	var buf [20]byte
	key := strconv.AppendUint(buf[:0], uint64(idx), 10)
	if a, ok := st.Interned[string(key)]; ok {
		return a, true
	}
	if st.baseInterned != nil {
		a, ok := st.baseInterned[string(key)]
		return a, ok
	}
	return 0, false
}

// concatIntAtom returns the atom of string s's text followed by the decimal
// text of safe integer n, as concatInt joins them, when that text is
// already interned. It formats into a stack buffer and indexes the map with
// the bytes, which allocates nothing; stored text is already paired and
// digits are ASCII, so the joined text needs no pairMarks. A text too long
// for the buffer reports false.
func (st *Strings) concatIntAtom(s StrID, n float64) (Atom, bool) {
	// Join the text and digits on the stack, then look the bytes up.
	var buf [64]byte
	text := st.Get(s)
	if len(text) > len(buf)-24 {
		return 0, false
	}
	key := strconv.AppendInt(append(buf[:0], text...), int64(n), 10)
	if a, ok := st.Interned[string(key)]; ok {
		return a, true
	}
	if st.baseInterned != nil {
		a, ok := st.baseInterned[string(key)]
		return a, ok
	}
	return 0, false
}

// Alloc allocates a new string buffer for s and returns its StrID.
func (st *Strings) Alloc(s string) StrID {
	return st.allocPaired(pairMarks(s))
}

// allocPaired allocates a string buffer for s, which the caller has already
// passed through pairMarks or built so it needs none, such as stored text
// followed by ASCII.
func (st *Strings) allocPaired(s string) StrID {
	return st.pushLeaf(s, false, 0)
}

// allocASCII appends text s, which must be all ASCII, measured already: its
// unit count is its byte length.
func (st *Strings) allocASCII(s string) StrID {
	return st.pushLeaf(s, true, uint32(len(s))+1)
}

// allocASCIIBytes copies pure-ASCII bytes b into the short-text slab when
// small (or a fresh string when larger) and returns its measured StrID.
func (st *Strings) allocASCIIBytes(b []byte) StrID {
	if len(b) == 0 {
		return st.allocASCII("")
	}
	dst := st.shortText(len(b))
	copy(dst, b)
	return st.allocASCII(unsafe.String(&dst[0], len(dst)))
}

// allocCopy copies string s into the short-text slab when small (detaching it
// from a reused builder buffer) and returns its StrID.
func (st *Strings) allocCopy(s string) StrID {
	if len(s) == 0 {
		return st.allocASCII("")
	}
	dst := st.shortText(len(s))
	copy(dst, s)
	return st.Alloc(unsafe.String(&dst[0], len(dst)))
}

// pushLeaf appends flat text s, with its form when the caller measured it,
// and returns its StrID.
func (st *Strings) pushLeaf(s string, ascii bool, units uint32) StrID {
	return st.put(s, 0, 0, len(s), false, ascii, units)
}

// pushRope appends a rope node joining left and right, byteLen bytes long,
// with its form when both operands were measured, and returns its StrID.
func (st *Strings) pushRope(left, right StrID, byteLen int, ascii bool, units uint32) StrID {
	return st.put("", left, right, byteLen, true, ascii, units)
}

// put appends an entry with the given fields and returns its StrID. The
// fields arrive in registers and are stored straight into the slot: an entry
// built on the stack and passed whole would reload its narrow stores with
// wide copies and stall until they retired.
func (st *Strings) put(text string, left, right StrID, byteLen int, rope, ascii bool, units uint32) StrID {
	// Fill the zero slot field by field, storing Text only when there is
	// text. Copying a whole entry in would send it through the runtime's
	// bulk write barrier while the collector marks; this way a rope stores
	// no pointer and a leaf stores one.
	var i int
	var slot *StrEntry
	if n := len(st.free); n > 0 {
		// A swept slot is zero, like a pushed one.
		i, slot = int(st.free[n-1]), st.bufs.At(int(st.free[n-1]))
		st.free = st.free[:n-1]
	} else if j, p, ok := st.bufs.tryPushZero(); ok {
		i, slot = j, p
	} else {
		i, slot = st.bufs.PushZero()
	}
	if text != "" {
		slot.Text = text
	}
	slot.Left, slot.Right, slot.ByteLen = left, right, uint32(byteLen)
	slot.meta = packStrMeta(rope, ascii, units)
	return StrID(i)
}

// Len returns the number of string buffers, including released ones.
func (st *Strings) Len() int { return st.bufs.Len() }

// unitInfo returns id's UTF-16 length and whether its text is all ASCII,
// in which case unit i is byte i. The first call measures the text, one
// pass, and caches the answer in the entry, so a loop reading a string's
// length or units pays that pass once instead of per read.
func (st *Strings) unitInfo(id StrID) (n int, ascii bool) {
	// Out-of-range ids read as empty, like Get.
	if int(id) >= st.bufs.Len() {
		return 0, true
	}

	// Every non-ASCII unit takes at least two bytes, so equal counts mean
	// ASCII; a rope flattens first.
	e := st.bufs.At(int(id))
	if e.units() == 0 && e.isRope() {
		st.Get(id)
	}
	u, _ := measured(e)
	return int(u), e.isASCII()
}

// ASCIIText returns id's text when it is all ASCII, so unit i is byte i,
// flattening a rope and measuring the text once; ok is false for any
// other text or an id out of range. A caller reading a short string by
// position takes its text, length and ASCII flag from this one lookup
// rather than one per read. Unlike unitInfo, which needs only the counts
// a rope may already carry, it flattens every rope, since a rope's entry
// holds no text of its own.
func (st *Strings) ASCIIText(id StrID) (text string, ok bool) {
	// Flatten a rope, then answer from the entry's measured form.
	if int(id) >= st.bufs.Len() {
		return "", false
	}
	e := st.bufs.At(int(id))
	if e.isRope() {
		st.Get(id)
	}
	if _, ok := measured(e); !ok || !e.isASCII() {
		return "", false
	}
	return e.Text, true
}

// knownUnits returns id's UTF-16 length when something has already measured
// it; otherwise ok is false and nothing changes. Like asciiByte it never
// measures or flattens, so a string's first length read takes the full path.
func (st *Strings) knownUnits(id StrID) (n int, ok bool) {
	if int(id) >= st.bufs.Len() {
		return 0, false
	}
	u := st.bufs.At(int(id)).units()
	return int(u) - 1, u != 0
}

// flatText returns id's text when it is flat, without flattening a rope; ok
// is false for a rope or an id out of range.
func (st *Strings) flatText(id StrID) (text string, ok bool) {
	if int(id) >= st.bufs.Len() {
		return "", false
	}
	e := st.bufs.At(int(id))
	return e.Text, !e.isRope()
}

// keyAtom returns the atom flat string id's text is interned as, or false
// for a rope or a text never interned. A cached answer costs one slot load;
// any other looks the text up in Interned and caches a hit. A miss stays
// uncached, as the text may be interned later.
func (st *Strings) keyAtom(id StrID) (Atom, bool) {
	// A cached string answers from its slot.
	slot := &st.keyAtoms[id&(keyAtomSlots-1)]
	if slot.id == id+1 {
		return slot.a, true
	}

	// Otherwise look the flat text up and remember a hit.
	text, ok := st.flatText(id)
	if !ok {
		return 0, false
	}
	a, ok := st.Lookup(text)
	if !ok {
		return 0, false
	}
	slot.id, slot.a = id+1, a
	return a, true
}

// internKey returns the atom flat string id's text interns as, interning
// it when it is new, or false for a rope. A cached answer costs one slot
// load; any other interns the text, one map lookup, and caches the atom,
// so a computed key read outside runHot hashes its text once.
func (st *Strings) internKey(id StrID) (Atom, bool) {
	// A cached string answers from its slot.
	slot := &st.keyAtoms[id&(keyAtomSlots-1)]
	if slot.id == id+1 {
		return slot.a, true
	}

	// Otherwise intern the flat text and remember its atom.
	text, ok := st.flatText(id)
	if !ok {
		return 0, false
	}
	a := st.Intern(text)
	slot.id, slot.a = id+1, a
	return a, true
}

// dropKeyAtoms empties every keyAtoms slot whose string the mark did not
// reach, so a freed StrID reused for other text never answers.
func (st *Strings) dropKeyAtoms(live *liveSet) {
	for i := range st.keyAtoms {
		e := &st.keyAtoms[i]
		if e.id != 0 && !live.hasStr(e.id-1) {
			*e = keyAtomEntry{}
		}
	}
}

// empty reports whether id's text is empty, from its byte length, which a
// rope records too, so it never flattens. An id out of range reads as empty,
// like Get.
func (st *Strings) empty(id StrID) bool {
	return int(id) >= st.bufs.Len() || st.bufs.At(int(id)).ByteLen == 0
}

// asciiByte returns the code unit at index key of id's text when the text
// is flat and already measured as all ASCII and key is an in-range integer
// index; otherwise ok is false and nothing changes, for UnitAt to decide. It
// never measures or flattens, so a string's first read takes the full path.
func (st *Strings) asciiByte(id StrID, key float64) (c byte, ok bool) {
	// Only a known flat ASCII text indexes by byte.
	if int(id) >= st.bufs.Len() {
		return 0, false
	}
	e := st.bufs.At(int(id))
	if e.isRope() || e.units() == 0 || !e.isASCII() {
		return 0, false
	}

	// An integer index inside the text reads its byte.
	i, ok := FastIndex(key)
	if !ok || i >= len(e.Text) {
		return 0, false
	}
	return e.Text[i], true
}

// UnitCount returns the UTF-16 length of id's text, measured once.
func (st *Strings) UnitCount(id StrID) int {
	n, _ := st.unitInfo(id)
	return n
}

// ASCII reports whether id's text is all ASCII, measured once.
func (st *Strings) ASCII(id StrID) bool {
	_, ascii := st.unitInfo(id)
	return ascii
}

// unitsCache holds the UTF-16 code units of one string, id. The units are
// never written after decoding, so a slice it returned stays valid after
// it moves on to another string.
type unitsCache struct {
	units []uint16
	id    StrID
}

// holds reports whether the cache has id's units.
func (c *unitsCache) holds(id StrID) bool { return c.units != nil && c.id == id }

// get returns id's units, decoding them unless the cache holds id.
func (c *unitsCache) get(st *Strings, id StrID) []uint16 {
	if !c.holds(id) {
		c.units, c.id = UnitsOf(st.Get(id)), id
	}
	return c.units
}

// drop forgets the units unless live still reaches their string.
func (c *unitsCache) drop(live *liveSet) {
	if c.units != nil && !live.hasStr(c.id) {
		c.units = nil
	}
}

// Units returns id's text as UTF-16 code units, decoded once into
// lastUnits, which the next call for id reuses while no other text is
// decoded. The slice is shared and is never written after it is returned,
// so it stays valid; callers must not modify it.
func (st *Strings) Units(id StrID) []uint16 { return st.lastUnits.get(st, id) }

// MatchUnits is Units for a regular expression's subject, cached apart
// from Units so matches and unit reads on different strings do not evict
// each other. Callers must not modify the slice.
func (st *Strings) MatchUnits(id StrID) []uint16 {
	if !st.matchUnits.holds(id) && st.lastUnits.holds(id) {
		st.matchUnits = st.lastUnits
	}
	return st.matchUnits.get(st, id)
}

// sliceShared returns the text of units [start, end) of non-ASCII string id
// as a part of id's own text, with the units, when finding both bounds from
// the nearer end of the text reads fewer units than the range holds. A
// parser that repeatedly cuts what it has read off the front of its source
// then pays for what it cuts and not for what is left. ok is false when a
// copy is cheaper, and when a bound falls inside a surrogate pair or a
// marked character lies on the way to it, which a copy handles.
func (st *Strings) sliceShared(id StrID, start, end int) (text string, units []uint16, ok bool) {
	// Leave a range that is cheaper to copy.
	n := st.UnitCount(id)
	if min(start, n-start)+min(end, n-end) >= end-start {
		return "", nil, false
	}

	// Find both bounds in the text and share what lies between.
	s := st.Get(id)
	i, ok := unitOffset(s, start, n)
	if !ok {
		return "", nil, false
	}
	j, ok := unitOffset(s, end, n)
	if !ok {
		return "", nil, false
	}
	return s[i:j], st.Units(id)[start:end:end], true
}

// unitOffset returns the byte offset of unit pos in s, n units long,
// walking from the nearer end. ok is false when pos falls inside a
// surrogate pair or the walk meets a character that a lone surrogate mark
// may belong to.
func unitOffset(s string, pos, n int) (offset int, ok bool) {
	// Start at the nearer end and count down the units to pos.
	forward := pos <= n-pos
	left := min(pos, n-pos)
	if !forward {
		offset = len(s)
	}
	for left > 0 {
		var r rune
		var size int
		if forward {
			r, size = utf8.DecodeRuneInString(s[offset:])
			offset += size
		} else {
			r, size = utf8.DecodeLastRuneInString(s[:offset])
			offset -= size
		}
		if r == LoneSurrogateMark || r >= 0xE000 && r <= 0xE7FF {
			return 0, false
		}
		left -= utf16.RuneLen(r)
	}
	return offset, left == 0
}

// UnitAt returns unit i of id's text. ASCII text reads the byte; other
// text reads the units Units decodes.
func (st *Strings) UnitAt(id StrID, i int) (uint16, bool) {
	n, ascii := st.unitInfo(id)
	switch {
	case i < 0 || i >= n:
		return 0, false
	case ascii:
		return uint16(st.Get(id)[i]), true
	}
	return st.Units(id)[i], true
}

// ConcatPair concatenates two StrIDs in O(1) time using an immutable cons-string rope
// for strings larger than 32 bytes, flattening lazily on first Get.
func (st *Strings) ConcatPair(a, b StrID) StrID {
	id, _ := st.ConcatPairWithin(a, b, math.MaxInt)
	return id
}

// ConcatPairWithin is ConcatPair for a join of at most max text bytes: a
// longer one makes nothing and reports false. The bound costs one compare
// of the lengths ConcatPair measures anyway.
func (st *Strings) ConcatPairWithin(a, b StrID, max int) (StrID, bool) {
	id, _, ok := st.concatPairCopied(a, b, max)
	return id, ok
}

// concatPairCopied is ConcatPairWithin that also returns the text bytes
// the join counts as copied, for the heap meter's charge from the lengths
// it measures: zero when it makes no string (an empty or out-of-range
// operand, or a join past max), only b's bytes when a is a rope or the
// extensible string, which the join links or appends to in place, and
// otherwise both operands' bytes.
func (st *Strings) concatPairCopied(a, b StrID, max int) (StrID, int, bool) {
	// An out-of-range operand yields the other one.
	if int(a) >= st.bufs.Len() {
		return b, 0, true
	}
	if int(b) >= st.bufs.Len() {
		return a, 0, true
	}

	// Measure both operands, taking a flat string's length from its text.
	ea := st.bufs.At(int(a))
	eb := st.bufs.At(int(b))
	la := int(ea.ByteLen)
	if !ea.isRope() {
		la = len(ea.Text)
	}
	lb := int(eb.ByteLen)
	if !eb.isRope() {
		lb = len(eb.Text)
	}

	// An empty operand yields the other one; a join past max makes nothing.
	if la == 0 {
		return b, 0, true
	}
	if lb == 0 {
		return a, 0, true
	}
	total := la + lb
	if total > max {
		return 0, 0, false
	}
	copied := total
	if ea.isRope() || st.hasExt && a == st.extID {
		copied = lb
	}

	// Join short flat strings eagerly, and otherwise record a rope node.
	// Without a surrogate mark to pair across the join, the text is copied
	// into the text block and the operands' measured form carried, as a
	// rope carries it; marked text pairs on a copy of its own.
	if !ea.isRope() && !eb.isRope() && total <= 32 {
		ua, _ := measured(ea)
		ub, _ := measured(eb)
		if !(ea.isASCII() && eb.isASCII()) && (HasMark(ea.Text) || HasMark(eb.Text)) {
			return st.allocPaired(pairMarks(ea.Text + eb.Text)), copied, true
		}
		out := st.shortText(total)
		copy(out, ea.Text)
		copy(out[la:], eb.Text)
		return st.pushLeaf(unsafe.String(unsafe.SliceData(out), total), ea.isASCII() && eb.isASCII(), ua+ub+1), copied, true
	}
	if st.hasExt && a == st.extID && !eb.isRope() && !HasMark(eb.Text) {
		return st.extend(ea, eb), copied, true
	}

	// Carry the operands' form to the rope, so reading its length does not
	// flatten it: UTF-16 lengths add, even where pairMarks joins a lone high
	// and low surrogate into a pair. A flat operand is measured here, once
	// per entry; an unmeasured rope operand leaves the rope unmeasured
	// rather than flatten it.
	var units uint32
	ascii := false
	if ua, oka := measured(ea); oka {
		if ub, okb := measured(eb); okb {
			units, ascii = ua+ub+1, ea.isASCII() && eb.isASCII()
		}
	}

	return st.pushRope(a, b, total, ascii, units), copied, true
}

// extend returns a new string of extensible string ea followed by flat eb,
// whose text has no surrogate mark to pair across the join, appending eb's
// text to the extensible buffer and making the result the extensible
// string. Its form is carried from the operands' as ConcatPair carries a
// rope's.
func (st *Strings) extend(ea, eb *StrEntry) StrID {
	// Append in place, or into a grown copy that the old strings no longer
	// share.
	st.ext = append(st.ext, eb.Text...)
	text := unsafe.String(unsafe.SliceData(st.ext), len(st.ext))
	ua, _ := measured(ea)
	ub, _ := measured(eb)
	st.extID = st.pushLeaf(text, ea.isASCII() && eb.isASCII(), ua+ub+1)
	return st.extID
}

// measured returns e's UTF-16 length, measuring a flat entry's text on
// first use; a rope reports false until something has measured it. An
// entry already measured returns without a call, so ConcatPair and extend
// inline this check and call measure only for new text.
func measured(e *StrEntry) (uint32, bool) {
	u := e.units()
	if u == 0 {
		if !measure(e) {
			return 0, false
		}
		u = e.units()
	}
	return u - 1, true
}

// measure records a flat entry's UTF-16 length and whether it is ASCII,
// scanning its text once, and reports false for an unmeasured rope.
func measure(e *StrEntry) bool {
	if e.isRope() {
		return false
	}
	n := UnitLen(e.Text)
	e.setUnits(uint32(n)+1, n == len(e.Text))
	return true
}

// Get returns the text of string buffer id, lazily flattening ropes once.
func (st *Strings) Get(id StrID) string {
	// Out-of-range ids read as empty and flat strings return their text.
	if int(id) >= st.bufs.Len() {
		return ""
	}
	e := st.bufs.At(int(id))
	if !e.isRope() {
		return e.Text
	}

	// Place every leaf at its offset, or, when the lengths do not add up,
	// walk the leaves left to right.
	size := int(e.ByteLen)
	buf, ok := st.placeLeaves(id, size)
	text := unsafe.String(unsafe.SliceData(buf), len(buf))
	if !ok {
		text = st.walkLeaves(id, size)
	}

	// Cache the flattened text with paired marks joined and drop the rope.
	// Placed text that pairing left alone is still the buffer's, which
	// becomes the extensible one.
	flat := pairMarks(text)
	e.Text = flat
	e.clearRope()
	if ok && len(flat) == len(buf) {
		st.ext, st.extID, st.hasExt = buf, id, true
	}
	return flat
}

// entryLen is the byte length of e's text: its text's length when flat and
// its recorded total when a rope.
func entryLen(e *StrEntry) int {
	if e.isRope() {
		return int(e.ByteLen)
	}
	return len(e.Text)
}

// placeLeaves writes the leaves of rope id into one buffer of size bytes,
// each subtree at the offset its left siblings' lengths give. A node with a
// flat child writes that child and moves to the other without stacking, so
// the chains that += and prefixing build, however long, walk in constant
// space; only a node whose children are both ropes stacks one. It reports
// false when the leaves do not fill exactly size bytes, as when a flattened
// operand's paired surrogate marks shortened it after its parent recorded
// its length.
func (st *Strings) placeLeaves(id StrID, size int) ([]byte, bool) {
	// Write each flat piece at its offset, checking it fits.
	buf := make([]byte, size)
	written := 0
	put := func(text string, off int) bool {
		if off < 0 || off+len(text) > size {
			return false
		}
		written += copy(buf[off:], text)
		return true
	}

	// Descend from the root, stacking only nodes with two rope children.
	type span struct {
		id  StrID
		off int
	}
	var stack []span
	cur := span{id, 0}
	for {
		e := st.bufs.At(int(cur.id))
		if !e.isRope() {
			if !put(e.Text, cur.off) {
				return nil, false
			}
			if len(stack) == 0 {
				break
			}
			cur = stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			continue
		}
		l, r := st.bufs.At(int(e.Left)), st.bufs.At(int(e.Right))
		rightOff := cur.off + entryLen(l)
		switch {
		case !l.isRope():
			if !put(l.Text, cur.off) {
				return nil, false
			}
			cur = span{e.Right, rightOff}
		case !r.isRope():
			if !put(r.Text, rightOff) {
				return nil, false
			}
			cur = span{e.Left, cur.off}
		default:
			stack = append(stack, span{e.Right, rightOff})
			cur = span{e.Left, cur.off}
		}
	}
	if written != size {
		return nil, false
	}
	return buf, true
}

// walkLeaves concatenates the leaves of rope id left to right with an
// explicit stack, for a rope whose recorded lengths placeLeaves cannot use.
func (st *Strings) walkLeaves(id StrID, size int) string {
	// Pop a node, writing a leaf or stacking its right then left child.
	var sb strings.Builder
	sb.Grow(size)
	stack := []StrID{id}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		ce := st.bufs.At(int(cur))
		if !ce.isRope() {
			sb.WriteString(ce.Text)
			continue
		}
		stack = append(stack, ce.Right, ce.Left)
	}
	return sb.String()
}

// Text returns the text of interned atom a.
func (st *Strings) Text(a Atom) string {
	if int(a) >= len(st.AtomStrs) {
		return ""
	}
	return st.Get(st.AtomStrs[a])
}

// AtomStr returns the StrID backing atom a.
func (st *Strings) AtomStr(a Atom) StrID {
	if int(a) >= len(st.AtomStrs) {
		return 0
	}
	return st.AtomStrs[a]
}

// TextIs reports whether string id's text is text, reading a flat entry in
// place and flattening a rope as Get does.
func (st *Strings) TextIs(id StrID, text string) bool {
	// A flat entry compares its own text.
	if int(id) < st.bufs.Len() {
		if e := st.bufs.At(int(id)); !e.isRope() {
			return e.Text == text
		}
	}
	return st.Get(id) == text
}

// ByteLen returns the byte length of string buffer id.
func (st *Strings) ByteLen(id StrID) int {
	return len(st.Get(id))
}

// AtLimit reports whether live string slots have reached limit.
func (st *Strings) AtLimit(limit int) bool {
	return st.Live() >= limit
}

// ConcatTexts stores the concatenation of texts, which are stored strings'
// text and so already pair their own surrogate marks, as one new string. The
// join is written once into a buffer of its exact size, carved from the
// shared block when short, and only the joins are left to pair.
func (st *Strings) ConcatTexts(texts []string) StrID {
	// Size the join, then copy each text into place.
	total := 0
	for _, t := range texts {
		total += len(t)
	}
	if total == 0 {
		return st.allocPaired("")
	}
	buf := st.shortText(total)
	at := 0
	for _, t := range texts {
		at += copy(buf[at:], t)
	}
	return st.allocPaired(pairMarks(unsafe.String(unsafe.SliceData(buf), total)))
}

// ConcatTextsASCII joins texts that the caller knows are all ASCII with total
// byte length total, skipping pairMarks and UTF-16 measurement.
func (st *Strings) ConcatTextsASCII(texts []string, total int) StrID {
	// Copy every ASCII part into a short-text slice and store it pre-measured.
	if total == 0 {
		return st.allocASCII("")
	}
	buf := st.shortText(total)
	at := 0
	for _, t := range texts {
		at += copy(buf[at:], t)
	}
	return st.pushLeaf(unsafe.String(unsafe.SliceData(buf), total), true, uint32(total)+1)
}

// textAndASCII returns string id's flat text and whether it is known pure ASCII.
// Flattening and measuring happen lazily without copying.
func (st *Strings) textAndASCII(id StrID) (string, bool) {
	// Return empty ASCII for out-of-range IDs, otherwise flatten and measure once.
	if int(id) >= st.bufs.Len() {
		return "", true
	}
	e := st.bufs.At(int(id))
	if e.isRope() {
		st.Get(id)
	}
	if e.units() == 0 {
		measure(e)
	}
	return e.Text, e.isASCII()
}

// IsASCIIString reports whether string s contains only ASCII bytes.
func IsASCIIString(s string) bool { return asciiPrefix(s) == len(s) }

// StringFromUnits encodes UTF-16 code units as VM text. Valid surrogate pairs
// become one code point, a lone surrogate becomes its U+10FFFF mark, and a
// literal U+10FFFF is doubled, so UnitsOf(StringFromUnits(u)) returns u.
func StringFromUnits(units []uint16) string {
	var b strings.Builder
	b.Grow(len(units))
	for i := 0; i < len(units); i++ {
		u := units[i]
		switch {
		case u >= 0xD800 && u <= 0xDBFF && i+1 < len(units) && units[i+1] >= 0xDC00 && units[i+1] <= 0xDFFF:
			r := utf16.DecodeRune(rune(u), rune(units[i+1]))
			i++
			if r == LoneSurrogateMark {
				b.WriteRune(LoneSurrogateMark)
			}
			b.WriteRune(r)
		case u >= 0xD800 && u <= 0xDFFF:
			b.WriteString(EncodeLoneSurrogate(u))
		default:
			b.WriteRune(rune(u))
		}
	}
	return b.String()
}

// pairMarks returns s with each marked high surrogate that is followed by a
// marked low surrogate replaced by the code point they form. Such a pair
// arises only when text is joined, inside or outside the VM, so Strings
// applies it to all text it stores: Alloc, Intern and every join. That keeps
// one spelling per UTF-16 sequence, which equality and interning rely on.
// Text without a mark is returned unchanged after one scan.
func pairMarks(s string) string {
	if !HasMark(s) {
		return s
	}
	return StringFromUnits(UnitsOf(s))
}

// UnitLen returns the UTF-16 length of VM text s, counting a marked lone
// surrogate as one unit.
func UnitLen(s string) int {
	// An ASCII prefix is one unit per byte; most text is all prefix.
	n := asciiPrefix(s)
	if n == len(s) {
		return n
	}

	// A mark is past ASCII, so only the rest can hold one; otherwise decode
	// the rest by rune.
	if HasMark(s[n:]) {
		return len(UnitsOf(s))
	}
	for _, r := range s[n:] {
		n += utf16.RuneLen(r)
	}
	return n
}

// asciiPrefix returns the length of the longest prefix of s that is all
// ASCII, testing eight bytes per step where a rune loop decodes one.
func asciiPrefix(s string) int {
	// Test whole words for a high bit, then finish byte by byte from the
	// first word that has one.
	i := 0
	for ; i+8 <= len(s); i += 8 {
		w := uint64(s[i]) | uint64(s[i+1])<<8 | uint64(s[i+2])<<16 | uint64(s[i+3])<<24 |
			uint64(s[i+4])<<32 | uint64(s[i+5])<<40 | uint64(s[i+6])<<48 | uint64(s[i+7])<<56
		if w&0x8080808080808080 != 0 {
			break
		}
	}
	for i < len(s) && s[i] < utf8.RuneSelf {
		i++
	}
	return i
}

// HostText converts VM text to the well-formed UTF-8 the host receives, as
// psychoscript's host_data does: each marked lone surrogate becomes U+FFFD and
// a doubled mark becomes the literal U+10FFFF it encodes.
func HostText(s string) string {
	// Copy a string without marks as is; otherwise replace each mark.
	if !HasMark(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		if r == LoneSurrogateMark && i < len(s) {
			next, nsize := utf8.DecodeRuneInString(s[i:])
			switch {
			case next == LoneSurrogateMark:
				i += nsize
			case next >= 0xE000 && next <= 0xE7FF:
				i += nsize
				r = utf8.RuneError
			}
		}
		b.WriteRune(r)
	}
	return b.String()
}
