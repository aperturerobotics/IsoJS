package cldr

import (
	"errors"
	"slices"
	"sync"

	"github.com/aperturerobotics/isojs/internal/table"
)

// Collator compares strings as ICU4X 2.4's Collator does with the
// compiled CLDR data.
type Collator struct {
	tables     *collationTables
	tailoring  *collationData
	diacritics []uint16
	reordering *collationReordering
	options    collatorBits
}

// errCollationData reports collation data ICU4X can't load for a locale.
var errCollationData = errors.New("cldr: no collation data")

// collationLoad is the data a locale's collator loads and the keys it
// found each at, "attribute/locale", or "/locale" when the request fell
// back to no attribute; empty for data it skips.
type collationLoad struct {
	metadata                                    uint32
	tailoring, diacritics, reordering           uint32
	metaKey, tailKey, diacriticsKey, reorderKey string
}

// loadCollation reads the data LocaleSpecificDataHolder loads: metadata,
// a tailoring and a reordering when the metadata says the locale has them,
// each at the requested attribute or else none; and diacritics, which a
// tailored-diacritics locale must have at the requested attribute and
// other locales take from the root.
func loadCollation(t *collationTables, p CollatorPrefs) (collationLoad, error) {
	// load finds keyed data at the requested attribute, else at none.
	var ld collationLoad
	load := func(keys map[string]uint32) (uint32, string, bool) {
		if v, at, ok := lookup(keys, p.Collation, p.Locale); ok {
			return v, p.Collation + "/" + at.String(), true
		}
		v, at, ok := lookup(keys, "", p.Locale)
		return v, "/" + at.String(), ok
	}

	// Load the metadata, then the tailoring and reordering it calls for.
	var ok bool
	if ld.metadata, ld.metaKey, ok = load(t.metadata); !ok {
		return ld, errCollationData
	}
	if ld.metadata&metaTailored != 0 {
		if ld.tailoring, ld.tailKey, ok = load(t.tailoringOf); !ok {
			return ld, errCollationData
		}
	}
	if ld.metadata&metaReordering != 0 {
		if ld.reordering, ld.reorderKey, ok = load(t.reorderingOf); !ok {
			return ld, errCollationData
		}
	}

	// Tailored diacritics must exist at the requested attribute; others
	// come from the root.
	if ld.metadata&metaTailoredDiacritics != 0 {
		v, at, ok := lookup(t.diacriticsOf, p.Collation, p.Locale)
		if !ok {
			return ld, errCollationData
		}
		ld.diacritics, ld.diacriticsKey = v, p.Collation+"/"+at.String()
		if len(t.diacritics[v]) > combiningDiacriticsCount {
			return ld, errCollationData
		}
		return ld, nil
	}
	if ld.diacritics, ok = t.diacriticsOf["/und"]; !ok || len(t.diacritics[ld.diacritics]) != combiningDiacriticsCount {
		return ld, errCollationData
	}
	return ld, nil
}

// combiningDiacriticsCount is the size of the root diacritics table,
// U+0300..U+034E.
const combiningDiacriticsCount = 0x4F

// CollationMetadata bits.
const (
	metaMaxVariableMask     = 0b11
	metaTailored            = 1 << 3
	metaTailoredDiacritics  = 1 << 4
	metaReordering          = 1 << 5
	metaLithuanianDotAbove  = 1 << 6
	metaBackwardSecondLevel = 1 << 7
	metaAlternateShifted    = 1 << 8
	metaCaseFirst           = 1 << 9
	metaUpperFirst          = 1 << 10
)

// NewCollator builds the collator for p and o, as Collator::try_new does,
// failing when the locale's collation data can't load.
func NewCollator(p CollatorPrefs, o CollatorOptions) (*Collator, error) {
	// Load the locale's data, then resolve the options against it.
	t := collation()
	ld, err := loadCollation(t, p)
	if err != nil {
		return nil, err
	}
	c := &Collator{tables: t, tailoring: &t.root, diacritics: t.diacritics[ld.diacritics]}
	if ld.metadata&metaTailored != 0 {
		c.tailoring = &t.tailorings[ld.tailoring]
	}
	if ld.metadata&metaReordering != 0 {
		c.reordering = &t.reorderings[ld.reordering]
	}
	c.options = resolveOptions(o, ld.metadata, p)
	return c, nil
}

// collatorBits is ICU4X's CollatorOptionsBitField: each option's value and
// whether it was set explicitly.
type collatorBits uint32

// CollatorOptionsBitField layout.
const (
	optStrengthMask        = 0b111
	optAlternateShifted    = 1 << 3
	optMaxVariableMask     = 0b01100000
	optMaxVariableShift    = 5
	optUpperFirst          = 1 << 8
	optCaseFirst           = 1 << 9
	optCaseLevel           = 1 << 10
	optBackwardSecondLevel = 1 << 11
	optNumeric             = 1 << 12
	optLithuanianDotAbove  = 1 << 13

	optExplicitStrength    = 1 << 31
	optExplicitMaxVariable = 1 << 30
	optExplicitAlternate   = 1 << 29
	optExplicitCaseLevel   = 1 << 28
	optExplicitCaseFirst   = 1 << 27
	optExplicitBackward    = 1 << 26
	optExplicitNumeric     = 1 << 25

	// ICU4X's Strength values.
	strengthPrimary    = 0
	strengthSecondary  = 1
	strengthTertiary   = 2
	strengthQuaternary = 3
	strengthIdentical  = 7
)

// set stores value in mask with its explicit flag, or clears both when
// unset.
func (b *collatorBits) set(mask, explicit, value uint32, isSet bool) {
	*b &^= collatorBits(mask | explicit)
	if isSet {
		*b |= collatorBits(explicit | value&mask)
	}
}

// resolve fills each field without an explicit value from defaults, as
// set_defaults does.
func (b *collatorBits) resolve(defaults collatorBits) {
	for _, f := range [][2]uint32{
		{optStrengthMask, optExplicitStrength},
		{optMaxVariableMask, optExplicitMaxVariable},
		{optAlternateShifted, optExplicitAlternate},
		{optCaseLevel, optExplicitCaseLevel},
		{optCaseFirst | optUpperFirst, optExplicitCaseFirst},
		{optBackwardSecondLevel, optExplicitBackward},
		{optNumeric, optExplicitNumeric},
	} {
		if uint32(*b)&f[1] == 0 {
			*b &^= collatorBits(f[0])
			*b |= defaults & collatorBits(f[0]|f[1])
		}
	}
}

// caseFirstBits are the option bits of a case-first value.
func caseFirstBits(c CaseFirst) uint32 {
	switch c {
	case CaseFirstLower:
		return optCaseFirst
	case CaseFirstUpper:
		return optCaseFirst | optUpperFirst
	}
	return 0
}

// resolveOptions is CollatorOptions::resolve: the options and keywords
// set explicitly, then the locale metadata's defaults, then ICU4X's.
func resolveOptions(o CollatorOptions, meta uint32, p CollatorPrefs) collatorBits {
	// The metadata's defaults.
	defaults := collatorBits(strengthTertiary)
	if meta&metaAlternateShifted != 0 {
		defaults.set(optAlternateShifted, optExplicitAlternate, optAlternateShifted, true)
	}
	if meta&metaBackwardSecondLevel != 0 {
		defaults.set(optBackwardSecondLevel, optExplicitBackward, optBackwardSecondLevel, true)
	}
	metaCase := CaseFirstFalse
	if meta&metaCaseFirst != 0 {
		metaCase = CaseFirstLower
		if meta&metaUpperFirst != 0 {
			metaCase = CaseFirstUpper
		}
	}
	defaults.set(optCaseFirst|optUpperFirst, optExplicitCaseFirst, caseFirstBits(metaCase), true)
	defaults.set(optMaxVariableMask, optExplicitMaxVariable, (meta&metaMaxVariableMask)<<optMaxVariableShift, true)

	// The explicit options.
	b := collatorBits(strengthTertiary)
	strength := [...]uint32{0, strengthPrimary, strengthSecondary, strengthTertiary, strengthQuaternary, strengthIdentical}[o.Strength]
	b.set(optStrengthMask, optExplicitStrength, strength, o.Strength != StrengthDefault)
	b.set(optMaxVariableMask, optExplicitMaxVariable, uint32(o.MaxVariable-1)<<optMaxVariableShift, o.MaxVariable != MaxVariableDefault)
	b.set(optAlternateShifted, optExplicitAlternate, optAlternateShifted*uint32(o.Alternate-1), o.Alternate != AlternateDefault)
	b.set(optCaseLevel, optExplicitCaseLevel, optCaseLevel*uint32(o.CaseLevel-1), o.CaseLevel != CaseLevelDefault)

	// The keywords, and the metadata's Lithuanian dot above, which no
	// option overrides.
	b.set(optCaseFirst|optUpperFirst, optExplicitCaseFirst, caseFirstBits(p.CaseFirst), p.CaseFirst != CaseFirstDefault)
	b.set(optNumeric, optExplicitNumeric, optNumeric*uint32(p.Numeric-1), p.Numeric != NumericDefault)
	b &^= optLithuanianDotAbove
	if meta&metaLithuanianDotAbove != 0 {
		b |= optLithuanianDotAbove
	}
	b.resolve(defaults)
	return b
}

func (b collatorBits) strength() uint32 { return uint32(b) & optStrengthMask }
func (b collatorBits) shifted() bool    { return b&optAlternateShifted != 0 }
func (b collatorBits) maxVariable() uint32 {
	return (uint32(b) & optMaxVariableMask) >> optMaxVariableShift
}
func (b collatorBits) caseLevel() bool           { return b&optCaseLevel != 0 }
func (b collatorBits) upperFirst() bool          { return b&optUpperFirst != 0 }
func (b collatorBits) backwardSecondLevel() bool { return b&optBackwardSecondLevel != 0 }
func (b collatorBits) numeric() bool             { return b&optNumeric != 0 }
func (b collatorBits) lithuanianDotAbove() bool  { return b&optLithuanianDotAbove != 0 }

// tertiaryMask returns the bits the tertiary level compares, with ok
// false when the strength stops before it: the case bits join the tertiary
// weight when case first is on without a case level.
func (b collatorBits) tertiaryMask() (uint16, bool) {
	if b.strength() <= strengthSecondary {
		return 0, false
	}
	if uint32(b)&(optCaseFirst|optCaseLevel) == optCaseFirst {
		return caseMask | tertiaryMask, true
	}
	return tertiaryMask, true
}

// variableTop is the primary below which CEs are variable, 0 when variable
// characters aren't shifted.
func (c *Collator) variableTop() uint32 {
	if !c.options.shifted() {
		return 0
	}
	return uint32(c.tables.lastPrimaries[c.options.maxVariable()])<<16 - 1 + 1
}

// reorder maps a primary through the locale's script reordering.
func (c *Collator) reorder(p uint32) uint32 {
	// Without a reordering, or with a reordered lead byte, map directly.
	r := c.reordering
	if r == nil {
		return p
	}
	if b := r.table[p>>24]; b != 0 || p <= noCEPrimary {
		return uint32(b)<<24 | p&0xFFFFFF
	}

	// A lead byte split between scripts maps by the range its primary is
	// in.
	if p >= r.minHighNoReorder {
		return p
	}
	q := p | 0xFFFF
	for _, rg := range r.ranges {
		if q < rg {
			return p + rg<<24
		}
	}
	return p
}

// Compare compares two UTF-16 strings, returning -1, 0 or 1. Lone
// surrogates compare as U+FFFD.
func (c *Collator) Compare(left, right []uint16) int {
	// Skip the common prefix, keeping a lead surrogate with its trail.
	i := 0
	for i < len(left) && i < len(right) && left[i] == right[i] {
		i++
	}
	if i != 0 && left[i-1] >= 0xD800 && left[i-1] <= 0xDBFF {
		i--
	}
	head := left[:i]
	if i == len(left) && i == len(right) {
		return 0
	}

	// Compare the tails; at identical strength, break a tie by NFD.
	headLen := len(head)
	ret := c.compareImpl(left[i:], right[i:], head, &headLen)
	if ret == 0 && c.options.strength() == strengthIdentical {
		return slices.Compare(c.nfd(left[headLen:]), c.nfd(right[headLen:]))
	}
	return ret
}

// mergeSeparatorPrimary is the primary of U+FFFE, below which no CE is
// variable.
const mergeSeparatorPrimary = 0x02000000

// lastChar decodes the last character of s, a lone surrogate as U+FFFD,
// and returns it with the length before it.
func lastChar(s []uint16) (rune, int) {
	// Join a trail surrogate to its lead; a lone surrogate is U+FFFD.
	n := len(s)
	u := s[n-1]
	if u >= 0xDC00 && u <= 0xDFFF && n >= 2 && s[n-2] >= 0xD800 && s[n-2] <= 0xDBFF {
		return (rune(s[n-2])-0xD800)<<10 + rune(u) - 0xDC00 + 0x10000, n - 2
	}
	if u >= 0xD800 && u <= 0xDFFF {
		return 0xFFFD, n - 1
	}
	return rune(u), n - 1
}

// startsWithStarter classifies an NFD trie value as compare_impl's prefix
// step does: the starter a decomposition begins with, whether it is a
// Hangul syllable, and false when the decomposition is more complex.
func startsWithStarter(c rune, v uint32) (rune, bool, bool) {
	switch {
	case v&^(backwardCombiningMarker|nonRoundTripMarker) == 0:
		return c, false, true
	case v&highZerosMask != 0 && v&lowZerosMask != 0:
		return rune(v & 0x7FFF), false, true
	case v == hangulSyllableMarker:
		return 0, true, true
	}
	return 0, false, false
}

// ce32Of returns c's CE32 in the tailoring or the root, with its data.
func (c *Collator) ce32Of(ch rune) (uint32, *collationData) {
	if x := c.tailoring.ce32For(ch); x != fallbackCE32 {
		return x, c.tailoring
	}
	return c.tables.root.ce32For(ch), &c.tables.root
}

// isSpecialTag reports whether x is a special CE32 with tag.
func isSpecialTag(x uint32, tag uint8) bool {
	return uint8(x) >= specialCE32LowByte && ce32Tag(x) == tag
}

// comparison is the working storage of one compareImpl: an iterator and the
// CEs read so far for each side.
type comparison struct {
	left, right       elements
	leftCEs, rightCEs []uint64
}

// comparisons keeps comparisons between calls, as a sort makes one per pair.
var comparisons = sync.Pool{New: func() any { return new(comparison) }}

// comparisonMax is the most entries, CEs and queued characters together, a
// pooled comparison keeps room for.
const comparisonMax = 1 << 12

// release drops the strings and the collator's data b read and returns b to
// comparisons, without its lists when they grew too large to keep.
func (b *comparison) release() {
	b.left.release()
	b.right.release()
	if cap(b.leftCEs)+cap(b.rightCEs)+b.left.room()+b.right.room() > comparisonMax {
		*b = comparison{}
	}
	comparisons.Put(b)
}

// compareImpl is ICU4X's compare_impl. It first moves the start back from
// the end of the common prefix head to a boundary no context reaches
// across, setting headLen to the prefix it keeps; then compares primaries
// while buffering every CE, and the later levels from the buffers.
func (c *Collator) compareImpl(leftTail, rightTail, head []uint16, headLen *int) int {
	// Borrow the working storage, and keep what the CE lists grow to.
	buf := comparisons.Get().(*comparison)
	defer buf.release()
	leftCEs, rightCEs := buf.leftCEs[:0], buf.rightCEs[:0]
	defer func() { buf.leftCEs, buf.rightCEs = leftCEs, rightCEs }()

	// Start both iterators at a boundary before the tails.
	vt := c.variableTop()
	left, right := &buf.left, &buf.right
	left.reset(leftTail, c)
	right.reset(rightTail, c)
	c.backUpToBoundary(left, right, head, headLen, vt)
	left.init()
	right.init()

	// Compare primaries, zeroing the lower weights of variable CEs and of
	// the ignorables after them.
	anyVariable := false
	primary := func(e *elements, ces *[]uint64) uint32 {
		for {
			ce := e.next()
			p := uint32(ce >> 32)
			if !(p < vt && p > mergeSeparatorPrimary) {
				*ces = append(*ces, ce)
				if p != 0 {
					return p
				}
				continue
			}
			anyVariable = true
			*ces = append(*ces, ce&0xFFFFFFFF00000000)
			for {
				ce := e.next()
				p := uint32(ce >> 32)
				if p != 0 && !(p < vt && p > mergeSeparatorPrimary) {
					*ces = append(*ces, ce)
					return p
				}
				*ces = append(*ces, ce&0xFFFFFFFF00000000)
			}
		}
	}
	for {
		lp := primary(left, &leftCEs)
		rp := primary(right, &rightCEs)
		if lp != rp {
			return cmp32(c.reorder(lp), c.reorder(rp))
		}
		if lp == noCEPrimary {
			break
		}
	}

	// Compare secondaries, then the case level.
	if c.options.strength() >= strengthSecondary {
		if r := compareSecondaries(leftCEs, rightCEs, c.options.backwardSecondLevel()); r != 0 {
			return r
		}
	}
	if c.options.caseLevel() {
		if r := c.compareCase(leftCEs, rightCEs); r != 0 {
			return r
		}
	}

	// Compare tertiaries; only shifted or quaternary weights go further.
	mask, ok := c.options.tertiaryMask()
	if !ok {
		return 0
	}
	r, anyQuaternary := c.compareTertiary(leftCEs, rightCEs, mask)
	if r != 0 {
		return r
	}
	if !anyVariable && !anyQuaternary {
		return 0
	}
	if c.options.strength() <= strengthTertiary {
		return 0
	}

	// Compare quaternaries: the primary of a shifted CE, else the high bits
	// of the tertiary.
	li, ri := ceCursor{ces: leftCEs}, ceCursor{ces: rightCEs}
	quaternary := func(it *ceCursor) uint32 {
		for {
			ce := it.next()
			var q uint32
			if uint16(ce) <= noCETertiary {
				q = uint32(ce >> 32)
			} else {
				q = uint32(ce) | ^uint32(quaternaryMask)
			}
			if q != 0 {
				return q
			}
		}
	}
	for {
		lq, rq := quaternary(&li), quaternary(&ri)
		if lq != rq {
			return cmp32(c.reorder(lq), c.reorder(rq))
		}
		if lq == noCEPrimary {
			return 0
		}
	}
}

// boundaryChar is a character at the edge of the common prefix as
// compare_impl tracks it: the starter its decomposition begins with, its
// CE32 and data once looked up (ce32 1 until then), and whether it starts
// with a starter at all.
type boundaryChar struct {
	c       rune
	ce32    uint32
	data    *collationData
	starter bool
}

// classify reads ch's NFD trie value v into a boundaryChar.
func classify(ch rune, v uint32, tailoring *collationData) boundaryChar {
	b := boundaryChar{c: ch, ce32: 1, data: tailoring}
	starter, hangul, ok := startsWithStarter(ch, v)
	switch {
	case !ok:
	case hangul:
		b.ce32, b.starter = fffdCE32, true
	default:
		b.c, b.starter = starter, true
	}
	return b
}

// lookUp fills in b's CE32 from the tailoring or the root.
func (c *Collator) lookUp(b *boundaryChar) {
	if b.ce32 == 1 {
		b.ce32, b.data = c.ce32Of(b.c)
	}
}

// joins reports whether a context can join head to a following tail
// character: head starts a contraction, tail has a prefix, tail may start
// with an ignorable that shifting joins, or both are digits of one run.
func (c *Collator) joins(head, tail *boundaryChar, vt uint32) bool {
	// Look the head up first; a contraction ends the check before the tail.
	c.lookUp(head)
	if isSpecialTag(head.ce32, tagContraction) && head.ce32&contractHasStarter != 0 {
		return true
	}
	c.lookUp(tail)
	if isSpecialTag(tail.ce32, tagPrefix) {
		return true
	}
	if vt != 0 && mayStartWithPrimaryIgnorable(tail.ce32, tail.data) {
		return true
	}
	return c.options.numeric() && isSpecialTag(head.ce32, tagDigit) && isSpecialTag(tail.ce32, tagDigit)
}

// backUpToBoundary prepends to both iterators the end of the common prefix
// that contexts could join to the differing tails: it steps back through
// head until the character before the tails starts a CE no contraction,
// prefix, variable shifting or digit run reaches across. It ports the
// 'prefix loop of compare_impl.
func (c *Collator) backUpToBoundary(left, right *elements, head []uint16, headLen *int, vt uint32) {
	// Read the head's last character, if any.
	if len(head) == 0 {
		return
	}
	nfd := &c.tables.nfd
	ch, rest := lastChar(head)
	head = head[:rest]
	v := nfd.get(ch)
	headLast := trieInfo(ch, v)
	hl := classify(ch, v, c.tailoring)

	// Check whether the boundary right after the head already works: both
	// tails' first characters must start with starters no context joins.
	if ld, ok := left.iterNext(); ok {
		left.prependUpcoming(ld)
		if rd, ok := right.iterNext(); ok {
			right.prependUpcoming(rd)
			if hl.starter {
				lf, rf := classify(ld.c, ld.tv, c.tailoring), classify(rd.c, rd.tv, c.tailoring)
				if lf.starter && rf.starter && !c.joinsEither(&hl, &lf, &rf, vt) {
					return
				}
			}
		}
	}

	// Step back one character at a time.
	for {
		left.prependUpcoming(headLast)
		right.prependUpcoming(headLast)
		tail := hl
		*headLen = len(head)
		if len(head) == 0 {
			return
		}
		ch, rest = lastChar(head)
		head = head[:rest]
		v = nfd.get(ch)
		headLast = trieInfo(ch, v)
		hl = classify(ch, v, c.tailoring)
		if hl.starter && tail.starter && !c.joins(&hl, &tail, vt) {
			return
		}
	}
}

// joinsEither is joins for a head and two tails, checked in compare_impl's
// order: the head's contraction, each tail's prefix, either tail's
// ignorable start, then a digit run into either tail.
func (c *Collator) joinsEither(head, lt, rt *boundaryChar, vt uint32) bool {
	// The head's contraction, then the tails' prefixes.
	c.lookUp(head)
	if isSpecialTag(head.ce32, tagContraction) && head.ce32&contractHasStarter != 0 {
		return true
	}
	c.lookUp(lt)
	c.lookUp(rt)
	if isSpecialTag(lt.ce32, tagPrefix) || isSpecialTag(rt.ce32, tagPrefix) {
		return true
	}

	// Shifting across an ignorable start, or a digit run.
	if vt != 0 && (mayStartWithPrimaryIgnorable(lt.ce32, lt.data) || mayStartWithPrimaryIgnorable(rt.ce32, rt.data)) {
		return true
	}
	return c.options.numeric() && isSpecialTag(head.ce32, tagDigit) && (isSpecialTag(lt.ce32, tagDigit) || isSpecialTag(rt.ce32, tagDigit))
}

// ceCursor reads a CE buffer forward, then noCE forever.
type ceCursor struct {
	ces []uint64
	i   int
}

func (c *ceCursor) next() uint64 {
	if c.i < len(c.ces) {
		c.i++
		return c.ces[c.i-1]
	}
	return noCE
}

// cmp32 orders two weights.
func cmp32[T ~uint16 | ~uint32](a, b T) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// compareSecondaries compares the nonzero secondaries, forward, or, with
// backward second level, from the end of each segment between merge
// separators.
func compareSecondaries(left, right []uint64, backward bool) int {
	// Forward: compare the next nonzero secondary of each side.
	sec := func(ce uint64) uint16 { return uint16(ce >> 16) }
	if !backward {
		li, ri := ceCursor{ces: left}, ceCursor{ces: right}
		for {
			var ls, rs uint16
			for ls == 0 {
				ls = sec(li.next())
			}
			for rs == 0 {
				rs = sec(ri.next())
			}
			if ls != rs {
				return cmp32(ls, rs)
			}
			if ls == noCESecondary {
				return 0
			}
		}
	}

	// split returns the CEs before the first separator, and those after it.
	split := func(s []uint64) ([]uint64, []uint64) {
		for i, ce := range s {
			if p := uint32(ce >> 32); p != 0 && p <= mergeSeparatorPrimary {
				return s[:i], s[i+1:]
			}
		}
		return s[:max(len(s)-1, 0)], nil
	}
	back := func(s *[]uint64) uint16 {
		for len(*s) > 0 {
			ce := (*s)[len(*s)-1]
			*s = (*s)[:len(*s)-1]
			if v := sec(ce); v != 0 {
				return v
			}
		}
		return noCESecondary
	}
	for len(left) > 0 {
		var lp, rp []uint64
		lp, left = split(left)
		rp, right = split(right)
		for {
			ls, rs := back(&lp), back(&rp)
			if ls != rs {
				return cmp32(ls, rs)
			}
			if ls == noCESecondary {
				break
			}
		}
	}
	return 0
}

// compareCase compares the case bits: at primary strength those of CEs
// with both a primary and lower weights, otherwise of CEs with a
// secondary. Lowercase sorts first unless upper first is on.
func (c *Collator) compareCase(left, right []uint64) int {
	primaryOnly := c.options.strength() == strengthPrimary
	li, ri := ceCursor{ces: left}, ceCursor{ces: right}
	read := func(it *ceCursor) uint32 {
		for {
			ce := it.next()
			if primaryOnly {
				if ce>>32 != 0 && uint32(ce) != 0 {
					return uint32(ce)
				}
			} else if uint16(ce>>16) != 0 {
				return uint32(ce)
			}
		}
	}
	for {
		l, r := read(&li), read(&ri)
		lc, rc := uint16(l)&caseMask, uint16(r)&caseMask
		if lc != rc {
			if c.options.upperFirst() {
				return -cmp32(lc, rc)
			}
			return cmp32(lc, rc)
		}
		if uint16(l>>16) == noCESecondary {
			return 0
		}
	}
}

// compareTertiary compares the masked tertiary weights, flipping case
// order for upper first, and reports whether any CE had quaternary bits.
func (c *Collator) compareTertiary(left, right []uint64, mask uint16) (int, bool) {
	var quaternaries uint32
	li, ri := ceCursor{ces: left}, ceCursor{ces: right}
	read := func(it *ceCursor) (uint16, uint32) {
		for {
			np := uint32(it.next())
			quaternaries |= np
			if t := uint16(np) & mask; t != 0 {
				return t, np
			}
		}
	}
	for {
		lt, lnp := read(&li)
		rt, rnp := read(&ri)
		if lt != rt {
			if c.options.upperFirst() {
				lt = flipCase(lt, lnp)
				rt = flipCase(rt, rnp)
			}
			return cmp32(lt, rt), false
		}
		if lt == noCETertiary {
			return 0, quaternaries&quaternaryMask != 0
		}
	}
}

// flipCase inverts the case bits of a tertiary weight for upper first.
func flipCase(t uint16, np uint32) uint16 {
	if t <= noCETertiary {
		return t
	}
	if np>>16 != 0 {
		return t ^ 0xC000
	}
	return t + 0x4000
}

// nfd returns the canonical decomposition of s as ICU4X's Decomposition
// iterator yields it, with U+FFFE as -1 so it sorts first, for the
// identical level.
func (c *Collator) nfd(s []uint16) []int32 {
	// flush writes the pending run of a starter and its non-starters in
	// canonical order; emit adds a character, flushing at each starter.
	t := c.tables
	e := &elements{src: s, tables: t}
	var out []int32
	var run []charClass
	flush := func() {
		slices.SortStableFunc(run, func(a, b charClass) int { return int(a.ccc) - int(b.ccc) })
		for _, r := range run {
			if r.c == 0xFFFE {
				out = append(out, -1)
			} else {
				out = append(out, int32(r.c))
			}
		}
		run = run[:0]
	}
	emit := func(ch rune) {
		ccc := cccOf(t.nfd.get(ch))
		if ccc == 0 {
			flush()
		}
		run = append(run, charClass{ch, ccc})
	}

	// Decompose each character by its trie value.
	for {
		ch, ok := e.readChar()
		if !ok {
			break
		}
		v := t.nfd.get(ch)
		switch {
		case uint32(ch)-hangulSBase < hangulSCount:
			off := uint32(ch) - hangulSBase
			emit(rune(hangulLBase + off/hangulNCount))
			emit(rune(hangulVBase + off%hangulNCount/hangulTCount))
			if tt := off % hangulTCount; tt != 0 {
				emit(rune(hangulTBase + tt))
			}
		case nfdSpecialNonStarter(v):
			run = append(run, table.Get(specialNonStarters, ch)...)
		case v&^(backwardCombiningMarker|nonRoundTripMarker) == 0 || nfdHasCCC(v):
			emit(ch)
		case v&highZerosMask != 0 && v&lowZerosMask != 0:
			emit(rune(v & 0x7FFF))
			emit(rune((v >> 15) & 0x7FFF))
		case v&highZerosMask == 0:
			emit(rune(uint16(v)))
		default:
			chars, _ := e.decomposition(v)
			for _, d := range chars {
				emit(d)
			}
		}
	}
	flush()
	return out
}
