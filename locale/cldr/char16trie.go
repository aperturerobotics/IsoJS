package cldr

// Char16Trie constants, from ICU4X's char16trie.
const (
	trieMaxBranchLinearSubNodeLength = 5
	trieMinLinearMatch               = 0x30
	trieMinValueLead                 = 0x40
	trieNodeTypeMask                 = trieMinValueLead - 1
	trieValueIsFinal                 = 0x8000
	trieMinTwoUnitValueLead          = 0x4000
	trieMinTwoUnitNodeValueLead      = 0x4040
	trieThreeUnitNodeValueLead       = 0x7FC0
	trieThreeUnitValueLead           = 0x7FFF
	trieMinTwoUnitDeltaLead          = 0xFC00
	trieThreeUnitDeltaLead           = 0xFFFF
)

// char16Cursor is ICU4X's Char16TrieCursor over a UCharsTrie, which maps the
// prefix and contraction strings of a CE32 to their CE32s. A step that
// leaves the trie sets pos to -1; remaining is the length left of a linear
// match node minus one, or -1 outside one.
type char16Cursor struct {
	trie      []uint16
	pos       int
	remaining int
}

// newChar16Cursor starts a cursor at the trie's root.
func newChar16Cursor(trie []uint16) char16Cursor {
	return char16Cursor{trie: trie, remaining: -1}
}

// get returns trie[i], with ok false past the end.
func (t *char16Cursor) get(i int) (uint16, bool) {
	if i >= 0 && i < len(t.trie) {
		return t.trie[i], true
	}
	return 0, false
}

// step advances by c, as two surrogates when it is supplementary.
func (t *char16Cursor) step(c rune) {
	if c > 0xFFFF {
		t.step16(uint16(c>>10 + 0xD7C0))
		c = c&0x3FF | 0xDC00
	}
	t.step16(uint16(c))
}

// step16 advances by one code unit.
func (t *char16Cursor) step16(c uint16) {
	if t.pos < 0 {
		return
	}
	if t.remaining >= 0 {
		if u, ok := t.get(t.pos); ok && u == c {
			t.remaining--
			t.pos++
		} else {
			t.pos = -1
		}
		return
	}
	t.pos = t.nextImpl(t.pos, c)
}

// value returns the value at the cursor, if it has one.
func (t *char16Cursor) value() (int32, bool) {
	// Only a node outside a linear match can hold a value.
	if t.remaining >= 0 || t.pos < 0 {
		return 0, false
	}
	lead, ok := t.get(t.pos)
	if !ok || lead < trieMinValueLead {
		return 0, false
	}
	var v int32
	if lead&trieValueIsFinal != 0 {
		v, ok = t.readValue(t.pos+1, lead&0x7FFF)
	} else {
		v, ok = t.readNodeValue(t.pos+1, lead)
	}
	if !ok {
		v = 0
	}
	return v, true
}

// isEmpty reports whether no further step can reach a value.
func (t *char16Cursor) isEmpty() bool {
	if t.pos < 0 {
		return true
	}
	if t.remaining >= 0 {
		return false
	}
	u, ok := t.get(t.pos)
	return !ok || u&trieValueIsFinal != 0
}

// branchNext follows the branch node at pos with length entries by in.
func (t *char16Cursor) branchNext(pos, length int, in uint16) int {
	// Read the length when the node doesn't hold it, then binary-search the
	// split units down to a linear list.
	if length == 0 {
		u, ok := t.get(pos)
		if !ok {
			return -1
		}
		length = int(u)
		pos++
	}
	length++
	for length > trieMaxBranchLinearSubNodeLength {
		u, ok := t.get(pos)
		if !ok {
			return -1
		}
		if in < u {
			length >>= 1
			pos = t.jumpByDelta(pos + 1)
		} else {
			length -= length >> 1
			pos = t.skipDelta(pos + 1)
		}
		if pos < 0 {
			return -1
		}
	}

	// Scan the linear list; a match either ends at a final value or jumps
	// by the value's delta.
	for {
		u, ok := t.get(pos)
		if !ok {
			return -1
		}
		if in == u {
			pos++
			node, ok := t.get(pos)
			if !ok {
				return -1
			}
			if node&trieValueIsFinal != 0 {
				return pos
			}
			pos++
			switch {
			case node < trieMinTwoUnitValueLead:
				pos += int(node)
			case node < trieThreeUnitValueLead:
				lo, ok := t.get(pos)
				if !ok {
					return -1
				}
				pos += int(node-trieMinTwoUnitValueLead)<<16 | int(lo)
				pos++
			default:
				hi, ok1 := t.get(pos)
				lo, ok2 := t.get(pos + 1)
				if !ok1 || !ok2 {
					return -1
				}
				pos += int(hi)<<16 | int(lo)
				pos += 2
			}
			return pos
		}
		length--
		if pos = t.skipValue(pos + 1); pos < 0 {
			return -1
		}
		if length <= 1 {
			break
		}
	}
	if u, ok := t.get(pos); ok && u == in {
		return pos + 1
	}
	return -1
}

// nextImpl follows the node at pos by in.
func (t *char16Cursor) nextImpl(pos int, in uint16) int {
	node, ok := t.get(pos)
	if !ok {
		return -1
	}
	pos++
	for {
		switch {
		case node < trieMinLinearMatch:
			return t.branchNext(pos, int(node), in)
		case node < trieMinValueLead:
			u, ok := t.get(pos)
			if ok && u == in {
				t.remaining = int(node-trieMinLinearMatch) - 1
				return pos + 1
			}
			return -1
		case node&trieValueIsFinal != 0:
			return -1
		default:
			pos = skipNodeValue(pos, node)
			node &= trieNodeTypeMask
		}
	}
}

// jumpByDelta returns the position the delta at pos points to.
func (t *char16Cursor) jumpByDelta(pos int) int {
	d, ok := t.get(pos)
	if !ok {
		return -1
	}
	switch {
	case d < trieMinTwoUnitDeltaLead:
		return pos + 1 + int(d)
	case d == trieThreeUnitDeltaLead:
		hi, ok1 := t.get(pos + 1)
		lo, ok2 := t.get(pos + 2)
		if !ok1 || !ok2 {
			return -1
		}
		return pos + (int(hi)<<16 | int(lo)) + 3
	default:
		lo, ok := t.get(pos + 1)
		if !ok {
			return -1
		}
		return pos + (int(d-trieMinTwoUnitDeltaLead)<<16 | int(lo)) + 2
	}
}

// skipValue returns the position after the value whose lead is at pos.
func (t *char16Cursor) skipValue(pos int) int {
	lead, ok := t.get(pos)
	if !ok {
		return -1
	}
	pos++
	switch lead &= 0x7FFF; {
	case lead < trieMinTwoUnitValueLead:
		return pos
	case lead < trieThreeUnitValueLead:
		return pos + 1
	default:
		return pos + 2
	}
}

// skipDelta returns the position after the delta at pos.
func (t *char16Cursor) skipDelta(pos int) int {
	d, ok := t.get(pos)
	if !ok {
		return -1
	}
	switch {
	case d < trieMinTwoUnitDeltaLead:
		return pos + 1
	case d == trieThreeUnitDeltaLead:
		return pos + 3
	default:
		return pos + 2
	}
}

// skipNodeValue returns the position after a node value with lead.
func skipNodeValue(pos int, lead uint16) int {
	switch {
	case lead < trieMinTwoUnitNodeValueLead:
		return pos
	case lead < trieThreeUnitNodeValueLead:
		return pos + 1
	default:
		return pos + 2
	}
}

// readValue reads a final value whose lead, without the final bit, is lead.
func (t *char16Cursor) readValue(pos int, lead uint16) (int32, bool) {
	switch {
	case lead < trieMinTwoUnitValueLead:
		return int32(lead), true
	case lead < trieThreeUnitValueLead:
		lo, ok := t.get(pos)
		return int32(lead-trieMinTwoUnitValueLead)<<16 | int32(lo), ok
	default:
		hi, ok1 := t.get(pos)
		lo, ok2 := t.get(pos + 1)
		return int32(hi)<<16 | int32(lo), ok1 && ok2
	}
}

// readNodeValue reads an intermediate node's value.
func (t *char16Cursor) readNodeValue(pos int, lead uint16) (int32, bool) {
	switch {
	case lead < trieMinTwoUnitNodeValueLead:
		return int32(lead>>6) - 1, true
	case lead < trieThreeUnitNodeValueLead:
		lo, ok := t.get(pos)
		return int32((lead&0x7FC0)-trieMinTwoUnitNodeValueLead)<<10 | int32(lo), ok
	default:
		hi, ok1 := t.get(pos)
		lo, ok2 := t.get(pos + 1)
		return int32(hi)<<16 | int32(lo), ok1 && ok2
	}
}
