package cldr

import (
	"slices"
	"unicode/utf16"

	"github.com/aperturerobotics/isojs/internal/table"
)

// Collation element constants, from ICU4X 2.4's icu_collator elements.rs.
const (
	// nonRoundTripMarker and backwardCombiningMarker flag NFD trie values.
	nonRoundTripMarker      = 1 << 30
	backwardCombiningMarker = 1 << 31
	// highZerosMask and lowZerosMask classify an NFD trie value: a two-BMP
	// decomposition has bits in both, a singleton none in the high mask.
	highZerosMask = 0x3FFF0000
	lowZerosMask  = 0xFFE0
	// hangulSyllableMarker is the NFD trie value of a Hangul syllable.
	hangulSyllableMarker = 1

	hangulSBase  = 0xAC00
	hangulLBase  = 0x1100
	hangulVBase  = 0x1161
	hangulTBase  = 0x11A7
	hangulTCount = 28
	hangulNCount = 588
	hangulSCount = 11172

	// combiningDiacriticsBase is the first code point of the diacritics
	// table, which maps U+0300..U+034E to secondaries.
	combiningDiacriticsBase = 0x0300

	caseMask       = 0xC000
	tertiaryMask   = 0x3F3F
	quaternaryMask = 0xC0

	specialCE32LowByte     = 0xC0
	fallbackCE32           = specialCE32LowByte
	longPrimaryCE32LowByte = 0xC1
	commonTertiaryCE       = 0x0500
	commonSecAndTerCE      = 0x05000000 | commonTertiaryCE

	contractNextCCC     = 0x200
	contractTrailingCCC = 0x400
	contractHasStarter  = 0x800

	// noCE ends a string's collation elements; its weights sort below all
	// others.
	noCEPrimary   = 1
	noCESecondary = 0x0100
	noCETertiary  = 0x0100
	noCE          = noCEPrimary<<32 | noCESecondary<<16 | noCETertiary

	fffdCE   = 0xFFFD0000<<32 | commonSecAndTerCE
	fffdCE32 = 0xFFFD0505

	// cccPlaceholder marks a canonical combining class not yet read.
	cccPlaceholder = 0xFF
)

// CE32 tags, the low four bits of a special CE32.
const (
	tagLongSecondary = 2
	tagExpansion32   = 5
	tagExpansion     = 6
	tagPrefix        = 8
	tagContraction   = 9
	tagDigit         = 10
	tagOffset        = 14
	tagImplicit      = 15
)

// ce32Tag returns a special CE32's tag.
func ce32Tag(x uint32) uint8 { return uint8(x) & 0xF }

// ce32Index returns the table index of an expansion, contraction, prefix,
// digit or offset CE32.
func ce32Index(x uint32) int { return int(x >> 13) }

// ce32Len returns an expansion CE32's length.
func ce32Len(x uint32) int { return int(x>>8) & 31 }

// ceSimpleOrLongPrimary expands a simple or long-primary CE32.
func ceSimpleOrLongPrimary(x uint32) (uint64, bool) {
	t := uint64(uint8(x))
	v := uint64(x)
	switch {
	case t < specialCE32LowByte:
		return (v&0xFFFF0000)<<32 | (v&0xFF00)<<16 | t<<8, true
	case t == longPrimaryCE32LowByte:
		return (v-t)<<32 | commonSecAndTerCE, true
	}
	return 0, false
}

// ceSelfContained expands a CE32 that needs no table: simple, long primary
// or long secondary.
func ceSelfContained(x uint32) (uint64, bool) {
	if ce, ok := ceSimpleOrLongPrimary(x); ok {
		return ce, true
	}
	if ce32Tag(x) == tagLongSecondary {
		return uint64(x & 0xFFFFFF00), true
	}
	return 0, false
}

// ceSelfContainedOrFFFD expands a self-contained CE32, or gives U+FFFD's CE
// for malformed data.
func ceSelfContainedOrFFFD(x uint32) uint64 {
	if ce, ok := ceSelfContained(x); ok {
		return ce
	}
	return fffdCE
}

// ceFromPrimary is a CE with primary p and common lower weights.
func ceFromPrimary(p uint32) uint64 { return uint64(p)<<32 | commonSecAndTerCE }

// ceFromSecondary is a CE with secondary s and no primary.
func ceFromSecondary(s uint16) uint64 { return uint64(s)<<16 | commonTertiaryCE }

// ceImplicit is the implicit CE of an unassigned code point.
func ceImplicit(c rune) uint64 {
	// Spread the code point over the second, third and lead bytes.
	v := uint32(c) + 1
	p := 2 + v%18*14
	v /= 18
	p |= (2 + v%254) << 8
	v /= 254
	p |= (4 + v%251) << 16
	p |= 0xFE << 24
	return ceFromPrimary(p)
}

// mayStartWithPrimaryIgnorable reports whether x's first CE may have a zero
// primary.
func mayStartWithPrimaryIgnorable(x uint32, data *collationData) bool {
	for {
		if uint8(x) < specialCE32LowByte {
			return x&0xFFFF0000 == 0
		}
		switch ce32Tag(x) {
		case tagExpansion:
			return data.primaryFromCEs(ce32Index(x)) == 0
		case tagExpansion32:
			x = data.ce32(ce32Index(x))
		case tagLongSecondary, tagContraction, tagPrefix:
			return true
		case tagDigit, tagOffset, tagImplicit:
			return false
		default:
			// Long primary is caught above; other tags are malformed data,
			// which ICU4X treats as possibly ignorable.
			return uint8(x) != longPrimaryCE32LowByte
		}
	}
}

// ce32For returns c's CE32 in data.
func (d *collationData) ce32For(c rune) uint32 { return d.trie.get(c) }

// ce32 returns ce32s[i], or U+FFFD's CE32 out of range.
func (d *collationData) ce32(i int) uint32 {
	if i < len(d.ce32s) {
		return d.ce32s[i]
	}
	return fffdCE32
}

// primaryFromCEs returns the primary of ces[i], or 0 out of range.
func (d *collationData) primaryFromCEs(i int) uint32 {
	if i < len(d.ces) {
		return uint32(d.ces[i] >> 32)
	}
	return 0
}

// ce32Run returns n CE32s from i, or U+FFFD's alone when out of range.
func (d *collationData) ce32Run(i, n int) []uint32 {
	if n > 0 && i+n <= len(d.ce32s) {
		return d.ce32s[i : i+n]
	}
	return []uint32{fffdCE32}
}

// ceRun returns n CEs from i, or U+FFFD's alone when out of range.
func (d *collationData) ceRun(i, n int) []uint64 {
	if n > 0 && i+n <= len(d.ces) {
		return d.ces[i : i+n]
	}
	return []uint64{fffdCE}
}

// defaultAndTrie reads the context at i: the CE32 without a match and the
// trie of suffixes or prefixes.
func (d *collationData) defaultAndTrie(i int) (uint32, char16Cursor) {
	if i+2 <= len(d.contexts) {
		return uint32(d.contexts[i])<<16 | uint32(d.contexts[i+1]), newChar16Cursor(d.contexts[i+2:])
	}
	return fffdCE32, newChar16Cursor(nil)
}

// ceFromOffset computes the CE of c from an offset CE32, whose CE holds a
// base code point and a step from its primary.
func (d *collationData) ceFromOffset(c rune, x uint32) uint64 {
	// Read the base CE: its primary, base code point, step and whether
	// the primary's second byte is compressible.
	i := ce32Index(x)
	if i >= len(d.ces) {
		return fffdCE
	}
	dataCE := d.ces[i]
	p := uint32(dataCE >> 32)
	lower := int32(uint32(dataCE))
	offset := (int32(c) - lower>>8) * (lower & 0x7F)
	compressible := lower&0x80 != 0

	// Add the offset to the primary's third, then second byte.
	offset += int32((p>>8)&0xFF) - 2
	primary := uint32(offset%254+2) << 8
	offset /= 254
	if compressible {
		offset += int32((p>>16)&0xFF) - 4
		primary |= uint32(offset%251+4) << 16
		offset /= 251
	} else {
		offset += int32((p>>16)&0xFF) - 2
		primary |= uint32(offset%254+2) << 16
		offset /= 254
	}
	return ceFromPrimary(primary | (p&0xFF000000 + uint32(offset)<<24))
}

// nfdHasCCC reports whether an NFD trie value is a non-starter's, holding
// its canonical combining class.
func nfdHasCCC(v uint32) bool { return v&0x3FFFFE00 == 0xD800 }

// nfdSpecialNonStarter reports whether an NFD trie value marks one of the
// non-starters whose decomposition the trie doesn't hold.
func nfdSpecialNonStarter(v uint32) bool { return v&0x3FFFFF00 == 0xD900 }

// cccOf reads the canonical combining class from an NFD trie value.
func cccOf(v uint32) uint8 {
	if nfdHasCCC(v) {
		return uint8(v)
	}
	return 0
}

// charClass is a character and its canonical combining class, which is
// cccPlaceholder until read.
type charClass struct {
	c   rune
	ccc uint8
}

// charInfo is a character, its canonical combining class and its NFD trie
// value.
type charInfo struct {
	charClass
	tv uint32
}

// nonStarter reports whether the character's decomposition begins with a
// non-starter.
func (c charInfo) nonStarter() bool { return nfdHasCCC(c.tv) }

// starterInfo is a starter that doesn't decompose.
func starterInfo(c rune) charInfo { return charInfo{charClass: charClass{c: c}} }

// nonZeroCCCInfo is a non-starter with a known class.
func nonZeroCCCInfo(c rune, ccc uint8) charInfo {
	return charInfo{charClass: charClass{c, ccc}, tv: 0xD800 | uint32(ccc)}
}

// trieInfo is a character with its NFD trie value; a special non-starter's
// class is left as the placeholder.
func trieInfo(c rune, tv uint32) charInfo {
	if nfdSpecialNonStarter(tv) {
		return charInfo{charClass{c, cccPlaceholder}, tv}
	}
	return charInfo{charClass{c, cccOf(tv)}, tv}
}

// specialNonStarters are the decompositions of the non-starters the NFD
// trie marks special: each maps to one or two non-starters. Sorted by code
// point.
var specialNonStarters = []table.Entry[rune, []charClass]{
	{Key: 0x0340, Val: []charClass{{0x0300, 230}}},
	{Key: 0x0341, Val: []charClass{{0x0301, 230}}},
	{Key: 0x0343, Val: []charClass{{0x0313, 230}}},
	{Key: 0x0344, Val: []charClass{{0x0308, 230}, {0x0301, 230}}},
	{Key: 0x0F73, Val: []charClass{{0x0F71, 129}, {0x0F72, 130}}},
	{Key: 0x0F75, Val: []charClass{{0x0F71, 129}, {0x0F74, 132}}},
	{Key: 0x0F81, Val: []charClass{{0x0F71, 129}, {0x0F80, 130}}},
}

// sortByCCC stably sorts characters by canonical combining class.
func sortByCCC(s []charInfo) {
	slices.SortStableFunc(s, func(a, b charInfo) int { return int(a.ccc) - int(b.ccc) })
}

// elements is ICU4X's CollationElements: it reads a UTF-16 string as
// canonically decomposed characters and yields their collation elements,
// matching prefixes, contractions, and in numeric mode digit runs. The
// iterator keeps a queue of upcoming decomposed characters and a queue of
// pending CEs; prefix holds the last two characters, newest first.
type elements struct {
	src []uint16
	pos int

	pending    []uint64
	pendingPos int
	prefix     [2]rune
	upcoming   []charInfo

	tables     *collationTables
	root       *collationData
	tailoring  *collationData
	diacritics []uint16
	numeric    bool
	lithuanian bool

	upcomingNormalized bool
}

// reset readies e to iterate src with c's tables, keeping its queues' room.
func (e *elements) reset(src []uint16, c *Collator) {
	*e = elements{
		pending:    e.pending[:0],
		upcoming:   e.upcoming[:0],
		src:        src,
		prefix:     [2]rune{0xFFFF, 0xFFFF},
		tables:     c.tables,
		root:       &c.tables.root,
		tailoring:  c.tailoring,
		diacritics: c.diacritics,
		numeric:    c.options.numeric(),
		lithuanian: c.options.lithuanianDotAbove(),
	}
}

// release drops everything e refers to but its queues' room.
func (e *elements) release() {
	*e = elements{pending: e.pending[:0], upcoming: e.upcoming[:0]}
}

// room is how many entries e's queues have room for.
func (e *elements) room() int { return cap(e.pending) + cap(e.upcoming) }

// readChar decodes the next character of src, a lone surrogate as U+FFFD.
func (e *elements) readChar() (rune, bool) {
	// Read one unit, joining a lead surrogate to the trail after it.
	if e.pos >= len(e.src) {
		return 0, false
	}
	u := e.src[e.pos]
	e.pos++
	switch {
	case u < 0xD800 || u > 0xDFFF:
		return rune(u), true
	case u <= 0xDBFF && e.pos < len(e.src) && utf16.IsSurrogate(rune(e.src[e.pos])) && e.src[e.pos] >= 0xDC00:
		lo := e.src[e.pos]
		e.pos++
		return utf16.DecodeRune(rune(u), rune(lo)), true
	}
	return 0xFFFD, true
}

// iterNext reads the next source character with its NFD trie value.
func (e *elements) iterNext() (charInfo, bool) {
	c, ok := e.readChar()
	if !ok {
		return charInfo{}, false
	}
	return trieInfo(c, e.tables.nfd.get(c)), true
}

// prependUpcoming puts c at the front of the queue, before init.
func (e *elements) prependUpcoming(c charInfo) {
	e.upcoming = slices.Insert(e.upcoming, 0, c)
}

// init readies the iterator after the caller has read and prepended
// characters: it gathers the non-starters after the last one and makes
// sure iteration begins at a starter.
func (e *elements) init() {
	if n := len(e.upcoming); n > 0 && e.upcoming[n-1].nonStarter() {
		for {
			ch, ok := e.iterNext()
			if !ok {
				break
			}
			e.upcoming = append(e.upcoming, ch)
			if !ch.nonStarter() {
				break
			}
		}
	}
	if len(e.upcoming) == 0 || e.upcoming[0].nonStarter() {
		e.prependUpcoming(starterInfo(0xFFFF))
		e.next()
	}
}

// nextInternal takes the first upcoming character, refilling an emptied
// queue from the source.
func (e *elements) nextInternal() (charInfo, bool) {
	// Pop the front, then refill an emptied queue.
	if len(e.upcoming) == 0 {
		return charInfo{}, false
	}
	ret := e.upcoming[0]
	e.upcoming = slices.Delete(e.upcoming, 0, 1)
	if len(e.upcoming) == 0 {
		if c, ok := e.iterNext(); ok {
			e.upcoming = append(e.upcoming, c)
		}
	}
	return ret, true
}

// maybeGatherCombining decomposes the non-starters at the front of the
// queue and reads on to the next starter.
func (e *elements) maybeGatherCombining() {
	// A queued run is normalized in place; a lone non-starter reads on.
	if len(e.upcoming) == 0 || !e.upcoming[0].nonStarter() {
		return
	}
	if len(e.upcoming) != 1 {
		e.ensureUpcomingNormalized()
		return
	}

	// Decompose the non-starter and the ones after it up to a starter.
	first := e.upcoming[0]
	e.upcoming = e.upcoming[:0]
	e.upcomingNormalized = true
	e.pushDecomposedCombining(first)
	for {
		ch, ok := e.iterNext()
		if !ok {
			return
		}
		if !ch.nonStarter() {
			e.upcoming = append(e.upcoming, ch)
			return
		}
		e.pushDecomposedCombining(ch)
	}
}

// ensureUpcomingNormalized decomposes and reorders the queue once, unless
// every character but a trailing starter decomposes to itself.
func (e *elements) ensureUpcomingNormalized() {
	// Skip a queue already normalized or already in NFD.
	if e.upcomingNormalized {
		return
	}
	e.upcomingNormalized = true
	n := len(e.upcoming)
	if n == 0 {
		return
	}
	head := e.upcoming
	if !e.upcoming[n-1].nonStarter() {
		if n == 1 {
			return
		}
		head = e.upcoming[:n-1]
	}
	if !slices.ContainsFunc(head, func(c charInfo) bool {
		return c.tv&^(backwardCombiningMarker|nonRoundTripMarker|hangulSyllableMarker) != 0
	}) {
		return
	}

	// Decompose each character and sort each run of non-starters.
	unnormalized := e.upcoming
	e.upcoming = make([]charInfo, 0, len(unnormalized)+4)
	start := 0
	for i, c := range unnormalized {
		switch {
		case c.nonStarter():
			e.pushDecomposedCombining(c)
		case i == len(unnormalized)-1:
			sortByCCC(e.upcoming[start:])
			e.upcoming = append(e.upcoming, c)
			return
		default:
			sortByCCC(e.upcoming[start:])
			start = e.pushDecomposedStarter(c)
		}
	}
	sortByCCC(e.upcoming[start:])
}

// pushDecomposedCombining queues a non-starter, decomposing a special one.
func (e *elements) pushDecomposedCombining(c charInfo) {
	if !nfdSpecialNonStarter(c.tv) {
		e.upcoming = append(e.upcoming, c)
		return
	}
	for _, d := range table.Get(specialNonStarters, c.c) {
		e.upcoming = append(e.upcoming, nonZeroCCCInfo(d.c, d.ccc))
	}
}

// decomposition returns the characters of a complex NFD trie value's
// decomposition and whether all but the first are non-starters.
func (e *elements) decomposition(v uint32) ([]rune, bool) {
	// The value packs an offset, a length and the non-starter flag.
	offset := int((v&^(3<<30))>>16) - 1
	lenBits := int(v & 0xF)
	onlyNonStarters := v&0x10 != 0

	// Offsets index the 16-bit table first, then the 24-bit one.
	t := e.tables
	if offset < len(t.scalars16) {
		n := lenBits + 2
		if offset < 0 || offset+n > len(t.scalars16) {
			return []rune{0xFFFD}, onlyNonStarters
		}
		out := make([]rune, n)
		for i, u := range t.scalars16[offset : offset+n] {
			out[i] = rune(u)
		}
		return out, onlyNonStarters
	}
	n := lenBits + 1
	o := offset - len(t.scalars16)
	if o+n > len(t.scalars24) {
		return []rune{0xFFFD}, onlyNonStarters
	}
	return t.scalars24[o : o+n], onlyNonStarters
}

// pushDecomposedStarter queues a starter's decomposition and returns where
// its trailing non-starters begin.
func (e *elements) pushDecomposedStarter(c charInfo) int {
	// A character that decomposes to itself, or a Hangul syllable, stays.
	oldLen := len(e.upcoming)
	d := c.tv
	if d&^(backwardCombiningMarker|nonRoundTripMarker) <= hangulSyllableMarker {
		e.upcoming = append(e.upcoming, c)
		return oldLen + 1
	}

	// Otherwise queue its decomposition by the value's form.
	highZeros := d&highZerosMask == 0
	lowZeros := d&lowZerosMask == 0
	switch {
	case !highZeros && !lowZeros:
		low := rune((d >> 15) & 0x7FFF)
		e.upcoming = append(e.upcoming, starterInfo(rune(d&0x7FFF)), trieInfo(low, e.tables.nfd.get(low)))
		return oldLen + 1
	case highZeros:
		// A singleton, or a surrogate marking a self-decomposing character.
		singleton := uint16(d)
		if singleton&0xFF00 == 0xD800 {
			e.upcoming = append(e.upcoming, c)
		} else {
			e.upcoming = append(e.upcoming, starterInfo(rune(singleton)))
		}
		return oldLen + 1
	}

	// A complex decomposition: its non-starters start after the last
	// starter in it.
	chars, onlyNonStarters := e.decomposition(d)
	for _, ch := range chars {
		e.upcoming = append(e.upcoming, trieInfo(ch, e.tables.nfd.get(ch)))
	}
	if onlyNonStarters {
		return oldLen + 1
	}
	i := len(e.upcoming) - 1
	for i >= 0 && e.upcoming[i].nonStarter() {
		i--
	}
	return i + 1
}

// pushDecomposedAndGatherCombining queues c's decomposition and the
// non-starters after it, in canonical order.
func (e *elements) pushDecomposedAndGatherCombining(c charInfo) {
	start := e.pushDecomposedStarter(c)
	for {
		ch, ok := e.iterNext()
		if !ok || !ch.nonStarter() {
			sortByCCC(e.upcoming[start:])
			if ok {
				e.upcoming = append(e.upcoming, ch)
			}
			return
		}
		e.pushDecomposedCombining(ch)
	}
}

// lookAhead returns the decomposed upcoming character at pos, reading and
// decomposing more of the source as needed.
func (e *elements) lookAhead(pos int) (charInfo, bool) {
	switch {
	case pos+1 == len(e.upcoming):
		c := e.upcoming[pos]
		e.upcoming = slices.Delete(e.upcoming, pos, pos+1)
		e.pushDecomposedAndGatherCombining(c)
	case pos == len(e.upcoming):
		c, ok := e.iterNext()
		if !ok {
			return charInfo{}, false
		}
		e.pushDecomposedAndGatherCombining(c)
	}
	if pos >= len(e.upcoming) {
		return charInfo{}, false
	}
	return e.upcoming[pos], true
}

// nextStartsWithStarter reports whether the queue is empty or begins with
// a starter.
func (e *elements) nextStartsWithStarter() bool {
	return len(e.upcoming) == 0 || !e.upcoming[0].nonStarter()
}

// prependAndSortNonStarterPrefixOfSuffix puts c at the front of the queue
// and reorders it with the non-starters that follow.
func (e *elements) prependAndSortNonStarterPrefixOfSuffix(c charInfo) {
	// Find the run of non-starters after c and sort c into it.
	end := len(e.upcoming)
	for i, ch := range e.upcoming {
		if !ch.nonStarter() {
			end = i
			break
		}
	}
	end++
	start := 0
	if c.nonStarter() {
		start = 1
	}
	e.prependUpcoming(c)
	sortByCCC(e.upcoming[start:end])
}

func (e *elements) prefixPush(c rune) {
	e.prefix[1] = e.prefix[0]
	e.prefix[0] = c
}

func (e *elements) markPrefixUnmatchable() { e.prefix[0] = 0xFFFF }

// ce32Of returns c's CE32 in the tailoring, or in the root when the
// tailoring falls back, with the data it came from.
func (e *elements) ce32Of(c rune) (uint32, *collationData) {
	if x := e.tailoring.ce32For(c); x != fallbackCE32 {
		return x, e.tailoring
	}
	return e.root.ce32For(c), e.root
}

// popPending returns the first pending CE, which the caller has just
// queued.
func (e *elements) popPending() uint64 {
	ret := e.pending[0]
	if len(e.pending) == 1 {
		e.pending = e.pending[:0]
	} else {
		e.pendingPos = 1
	}
	return ret
}
