package cldr

import (
	"slices"

	"github.com/aperturerobotics/isojs/internal/table"
)

// next returns the next collation element, noCE at the end. It ports
// CollationElements::next: fast paths for characters whose CE needs no
// context, then the general loop, which expands the starter's CE32 through
// prefixes, contractions (including discontiguous ones over skipped
// non-starters) and numeric digit runs, then the CEs of the non-starters
// that follow it.
func (e *elements) next() uint64 {
	// Return buffered CEs first.
	if e.pendingPos < len(e.pending) {
		ret := e.pending[e.pendingPos]
		e.pendingPos++
		if e.pendingPos == len(e.pending) {
			e.pending = e.pending[:0]
			e.pendingPos = 0
		}
		return ret
	}

	// Take the next character; Hangul syllables have their own path.
	cv, ok := e.nextInternal()
	if !ok {
		return noCE
	}
	c := cv.c
	if off := uint32(c) - hangulSBase; off < hangulSCount {
		return e.hangul(off)
	}

	// Find the starter's CE32, returning at once when the CE needs no
	// context, and collect the decomposition's non-starters.
	var ce32 uint32
	data := e.tailoring
	var combining []charClass
	d := cv.tv
	highZeros := d&highZerosMask == 0
	lowZeros := d&lowZerosMask == 0
	switch {
	case d&^(backwardCombiningMarker|nonRoundTripMarker) == 0:
		if j := uint32(c) - hangulLBase; j < uint32(len(e.tables.jamo)) {
			data, ce32 = e.root, e.tables.jamo[j]
		} else {
			ce32, data = e.ce32Of(c)
		}
		if e.nextStartsWithStarter() {
			if ce, ok := ceSimpleOrLongPrimary(ce32); ok {
				e.prefixPush(c)
				return ce
			}
			if ce32Tag(ce32) == tagContraction && ce32&contractNextCCC != 0 {
				def, _ := data.defaultAndTrie(ce32Index(ce32))
				if ce, ok := ceSimpleOrLongPrimary(def); ok {
					e.prefixPush(c)
					return ce
				}
			}
		}
	case !highZeros && !lowZeros:
		c = rune(d & 0x7FFF)
		ce32, data = e.ce32Of(c)
		comb := rune((d >> 15) & 0x7FFF)
		if ce, ok := e.twoCharFastPath(ce32, data, comb); ok {
			return ce
		}
		combining = append(combining, charClass{comb, cccPlaceholder})
	case highZeros:
		c = rune(uint16(d))
		ce32, data = e.ce32Of(c)
		if e.nextStartsWithStarter() {
			if ce, ok := ceSimpleOrLongPrimary(ce32); ok {
				e.prefixPush(c)
				return ce
			}
		}
	default:
		chars, onlyNonStarters := e.decomposition(d)
		c = chars[0]
		tail := chars[1:]
		for i, ch := range tail {
			ccc := cccOf(e.tables.nfd.get(ch))
			if onlyNonStarters || ccc != 0 {
				combining = append(combining, charClass{ch, ccc})
				continue
			}
			// A starter inside the decomposition: queue it and what
			// follows, reordered with the non-starters after it.
			e.maybeGatherCombining()
			for j := len(tail) - 1; j > i; j-- {
				e.prependAndSortNonStarterPrefixOfSuffix(trieInfo(tail[j], e.tables.nfd.get(tail[j])))
			}
			e.prependAndSortNonStarterPrefixOfSuffix(starterInfo(ch))
			break
		}
		ce32, data = e.ce32Of(c)
	}

	// Gather the non-starters, then resolve the CE32 to CEs, following
	// contractions, prefixes and other indirections.
	mayHaveContractedStarter := false
	combining = e.collectCombining(combining)
	lookedAhead, drainFromUpcoming := 0, 0
outer:
	for {
	ce32loop:
		for {
			if ce, ok := ceSelfContained(ce32); ok {
				e.pending = append(e.pending, ce)
				break ce32loop
			}
			switch ce32Tag(ce32) {
			case tagExpansion32:
				for _, u := range data.ce32Run(ce32Index(ce32), ce32Len(ce32)) {
					e.pending = append(e.pending, ceSelfContainedOrFFFD(u))
				}
				break ce32loop
			case tagExpansion:
				e.pending = append(e.pending, data.ceRun(ce32Index(ce32), ce32Len(ce32))...)
				break ce32loop
			case tagPrefix:
				def, trie := data.defaultAndTrie(ce32Index(ce32))
				ce32 = def
				for _, ch := range e.prefix {
					trie.step(ch)
					if v, ok := trie.value(); ok {
						ce32 = uint32(v)
					}
					if trie.isEmpty() {
						break
					}
				}
				continue ce32loop
			case tagContraction:
				var contracted bool
				ce32, combining, contracted = e.contract(ce32, data, combining, &lookedAhead, &drainFromUpcoming)
				if contracted {
					mayHaveContractedStarter = true
				}
				continue ce32loop
			case tagDigit:
				if !e.numeric {
					ce32 = data.ce32(ce32Index(ce32))
					continue ce32loop
				}
				digits := []uint8{uint8(ce32>>8) & 0xF}
				if len(combining) == 0 {
					mayHaveContractedStarter = true
					e.ensureUpcomingNormalized()
					for {
						up, ok := e.lookAhead(lookedAhead)
						if !ok {
							break
						}
						lookedAhead++
						ce32, _ = e.ce32Of(up.c)
						if uint8(ce32) < specialCE32LowByte || ce32Tag(ce32) != tagDigit {
							break
						}
						drainFromUpcoming = lookedAhead
						digits = append(digits, uint8(ce32>>8)&0xF)
					}
				}
				e.pushNumeric(digits)
				break ce32loop
			case tagOffset:
				e.pending = append(e.pending, data.ceFromOffset(c, ce32))
				break ce32loop
			case tagImplicit:
				e.pending = append(e.pending, ceImplicit(c))
				break ce32loop
			default:
				e.pending = append(e.pending, fffdCE)
				break ce32loop
			}
		}

		// Give the non-starters their secondaries from the diacritics table,
		// and start the loop again at the first one outside it.
		e.prefixPush(c)
		for {
			for i := 0; i < len(combining); i++ {
				c = combining[i].c
				if di := uint32(c) - combiningDiacriticsBase; di < uint32(len(e.diacritics)) {
					if c == 0x0307 && e.lithuanian && i+1 < len(combining) {
						if n := combining[i+1].c; n == 0x0300 || n == 0x0301 || n == 0x0303 {
							continue
						}
					}
					e.pending = append(e.pending, ceFromSecondary(e.diacritics[di]))
					e.markPrefixUnmatchable()
					continue
				}
				combining = combining[i+1:]
				ce32, data = e.ce32Of(c)
				continue outer
			}
			combining = combining[:0]

			// Consume the characters a contraction or digit run matched,
			// then gather any non-starters after a contracted starter.
			for _, ch := range e.upcoming[:drainFromUpcoming] {
				e.prefixPush(ch.c)
			}
			e.upcoming = slices.Delete(e.upcoming, 0, drainFromUpcoming)
			if len(e.upcoming) == 0 {
				if ch, ok := e.iterNext(); ok {
					e.upcoming = append(e.upcoming, ch)
				}
			}
			if mayHaveContractedStarter {
				mayHaveContractedStarter = false
				if !e.nextStartsWithStarter() {
					drainFromUpcoming, lookedAhead = 0, 0
					combining = e.collectCombining(combining)
					continue
				}
			}
			return e.popPending()
		}
	}
}

// twoCharFastPath returns the CEs of a starter whose decomposition adds one
// diacritic, when no non-starter follows and the pair needs no contraction
// beyond the diacritic itself.
func (e *elements) twoCharFastPath(ce32 uint32, data *collationData, comb rune) (uint64, bool) {
	// The diacritic must be the last character before a starter.
	if !e.nextStartsWithStarter() {
		return 0, false
	}
	di := uint32(comb) - combiningDiacriticsBase
	if di >= uint32(len(e.diacritics)) {
		return 0, false
	}

	// A simple CE takes the diacritic's secondary as a second CE.
	secondary := e.diacritics[di]
	if ce, ok := ceSimpleOrLongPrimary(ce32); ok {
		e.pending = append(e.pending, ceFromSecondary(secondary))
		e.markPrefixUnmatchable()
		return ce, true
	}
	if ce32Tag(ce32) != tagContraction || ce32&contractNextCCC == 0 {
		return 0, false
	}
	def, trie := data.defaultAndTrie(ce32Index(ce32))
	trie.step(comb)
	if v, ok := trie.value(); ok {
		if trie.isEmpty() || ce32&contractHasStarter == 0 {
			if ce, ok := ceSimpleOrLongPrimary(uint32(v)); ok {
				e.markPrefixUnmatchable()
				return ce, true
			}
		}
		return 0, false
	}
	if ce, ok := ceSimpleOrLongPrimary(def); ok {
		e.pending = append(e.pending, ceFromSecondary(secondary))
		e.markPrefixUnmatchable()
		return ce, true
	}
	return 0, false
}

// hangul returns the first CE of the Hangul syllable at off from U+AC00,
// queuing the rest, or queuing its trailing jamo as characters when
// non-starters follow.
func (e *elements) hangul(off uint32) uint64 {
	// Split the syllable into jamo.
	l := off / hangulNCount
	v := off % hangulNCount / hangulTCount
	t := off % hangulTCount
	jamo := e.tables.jamo
	e.markPrefixUnmatchable()
	if e.nextStartsWithStarter() {
		e.pending = append(e.pending, ceSelfContainedOrFFFD(jamo[hangulVBase-hangulLBase+v]))
		if t != 0 {
			e.pending = append(e.pending, ceSelfContainedOrFFFD(jamo[hangulTBase-hangulLBase+t]))
		}
		return ceSelfContainedOrFFFD(jamo[l])
	}
	if t != 0 {
		e.pending = append(e.pending, ceSelfContainedOrFFFD(jamo[hangulVBase-hangulLBase+v]))
		e.prependUpcoming(starterInfo(rune(hangulTBase + t)))
	} else {
		e.prependUpcoming(starterInfo(rune(hangulVBase + v)))
	}
	return ceSelfContainedOrFFFD(jamo[l])
}

// contract matches a contraction CE32's suffixes against the non-starters
// in combining, skipping blocked ones as discontiguous matching allows, and
// then against the upcoming characters when a suffix holds a starter. It
// returns the CE32 to continue with, the unmatched non-starters, and
// whether it looked ahead past the starter.
func (e *elements) contract(ce32 uint32, data *collationData, combining []charClass, lookedAhead, drainFromUpcoming *int) (uint32, []charClass, bool) {
	// Read the contraction's flags and its default CE32.
	everyNext := ce32&contractNextCCC != 0
	hasStarter := ce32&contractHasStarter != 0
	trailing := ce32&contractTrailingCCC != 0
	def, trie := data.defaultAndTrie(ce32Index(ce32))
	ce32 = def
	if everyNext && len(combining) == 0 {
		return ce32, combining, false
	}

	// Match the collected non-starters.
	longestState := trie
	longestIndex, attempt, i := 0, 0, 0
	var skipped uint8
	var removals []int
	for i < len(combining) {
		ch := combining[i]
		trie.step(ch.c)
		v, hasValue := trie.value()
		empty := trie.isEmpty()
		switch {
		case skipped < ch.ccc && hasValue:
			combining = slices.Delete(combining, i, i+1)
			for len(removals) > 0 {
				idx := removals[len(removals)-1]
				removals = removals[:len(removals)-1]
				combining = slices.Delete(combining, idx, idx+1)
				i--
			}
			ce32 = uint32(v)
			if empty {
				return ce32, combining, false
			}
			attempt, longestIndex, longestState = 0, i, trie
		case !hasValue && !empty:
			removals = append(removals, i)
			i++
		default:
			removals = removals[:0]
			skipped = ch.ccc
			attempt++
			i = longestIndex + attempt
			trie = longestState
		}
	}
	if !hasStarter || len(combining) != 0 {
		return ce32, combining, false
	}

	// Match the upcoming characters, starters included, and then any
	// non-starters after them discontiguously.
	e.ensureUpcomingNormalized()
	for {
		ch, ok := e.lookAhead(*lookedAhead)
		*lookedAhead++
		if !ok {
			return ce32, combining, true
		}
		trie.step(ch.c)
		if v, ok := trie.value(); ok {
			*drainFromUpcoming = *lookedAhead
			ce32 = uint32(v)
			if trie.isEmpty() {
				return ce32, combining, true
			}
			longestState = trie
			continue
		}
		if !trie.isEmpty() {
			continue
		}
		if !trailing || !ch.nonStarter() {
			return ce32, combining, true
		}
		trie = longestState
		longestIndex, attempt, i = 0, 0, 0
		skipped = ch.ccc
		e.ensureUpcomingNormalized()
		for {
			ch, ok := e.lookAhead(*lookedAhead + i)
			if !ok || ch.ccc == 0 {
				return ce32, combining, true
			}
			trie.step(ch.c)
			v, hasValue := trie.value()
			empty := trie.isEmpty()
			switch {
			case skipped < ch.ccc && hasValue:
				e.upcoming = slices.Delete(e.upcoming, *lookedAhead+i, *lookedAhead+i+1)
				for len(removals) > 0 {
					idx := *lookedAhead + removals[len(removals)-1]
					removals = removals[:len(removals)-1]
					e.upcoming = slices.Delete(e.upcoming, idx, idx+1)
					i--
				}
				ce32 = uint32(v)
				if empty {
					return ce32, combining, true
				}
				attempt, longestIndex, longestState = 0, i, trie
			case !hasValue && !empty:
				removals = append(removals, i)
				i++
			default:
				removals = removals[:0]
				skipped = ch.ccc
				attempt++
				i = longestIndex + attempt
				trie = longestState
			}
		}
	}
}

// pushNumeric queues the numeric-mode primaries of a digit run: leading
// zeros dropped, values below about a million as up to three bytes, longer
// runs as digit pairs in chunks of 254 digits.
func (e *elements) pushNumeric(digits []uint8) {
	np := uint32(e.tables.numericPrimary) << 24
	remaining := digits
	for len(remaining) > 0 {
		for {
			if len(remaining) == 0 {
				remaining = []uint8{0}
				break
			}
			if remaining[0] != 0 {
				break
			}
			remaining = remaining[1:]
		}
		head := remaining
		remaining = nil
		if len(head) > 254 {
			head, remaining = head[:254], head[254:]
		}
		if len(head) <= 7 {
			value := uint32(0)
			for _, dg := range head {
				value = value*10 + uint32(dg)
			}
			firstByte, numBytes := uint32(2), uint32(74)
			if value < numBytes {
				e.pending = append(e.pending, ceFromPrimary(np|(firstByte+value)<<16))
				continue
			}
			value -= numBytes
			firstByte += numBytes
			numBytes = 40
			if value < numBytes*254 {
				e.pending = append(e.pending, ceFromPrimary(np|(firstByte+value/254)<<16|(2+value%254)<<8))
				continue
			}
			value -= numBytes * 254
			firstByte += numBytes
			numBytes = 16
			if value < numBytes*254*254 {
				p := np | (2 + value%254)
				value /= 254
				p |= (2 + value%254) << 8
				value /= 254
				p |= (firstByte + value%254) << 16
				e.pending = append(e.pending, ceFromPrimary(p))
				continue
			}
		}

		n := len(head)
		numPairs := uint32(n+1) / 2
		p := np | (132-4+numPairs)<<16
		for head[n-1] == 0 && head[n-2] == 0 {
			n -= 2
		}
		ds := head[:n]
		var pair uint32
		if n&1 == 1 {
			pair, ds = uint32(ds[0]), ds[1:]
		} else {
			pair, ds = uint32(ds[0])*10+uint32(ds[1]), ds[2:]
		}
		pair = 11 + 2*pair
		shift := uint32(8)
		for len(ds) >= 2 {
			if shift == 0 {
				p |= pair
				e.pending = append(e.pending, ceFromPrimary(p))
				p = np
				shift = 16
			} else {
				p |= pair << shift
				shift -= 8
			}
			pair = 11 + 2*(uint32(ds[0])*10+uint32(ds[1]))
			ds = ds[2:]
		}
		p |= (pair - 1) << shift
		e.pending = append(e.pending, ceFromPrimary(p))
	}
}

// collectCombining moves the upcoming non-starters to combining, expanding
// the special ones, and sorts them by class when there are several.
func (e *elements) collectCombining(combining []charClass) []charClass {
	for !e.nextStartsWithStarter() {
		ch, _ := e.nextInternal()
		if d, ok := table.Find(specialNonStarters, ch.c); ok {
			combining = append(combining, d...)
		} else {
			combining = append(combining, ch.charClass)
		}
	}
	if len(combining) > 1 {
		for i := range combining {
			if combining[i].ccc == cccPlaceholder {
				combining[i].ccc = cccOf(e.tables.nfd.get(combining[i].c))
			}
		}
		slices.SortStableFunc(combining, func(a, b charClass) int { return int(a.ccc) - int(b.ccc) })
	}
	return combining
}
