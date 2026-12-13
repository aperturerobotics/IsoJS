package cldr

import (
	_ "embed"
	"encoding/binary"
	"sync"
)

// collationBlob holds ICU4X 2.4's collation data and the NFD data the
// collator decomposes with, written by cldr-tables.rs's collation_blob:
// little-endian integers, each array preceded by its u32 length.
//
//go:embed collation.bin
var collationBlob []byte

// codePointTrie is an ICU4X CodePointTrie of u32 values: a Fast or Small
// trie whose index maps a code point to its position in data.
type codePointTrie struct {
	// highStart is the first code point all of whose values are data[len-2].
	highStart uint32
	// small reports a Small trie, whose fast index covers only U+0000..U+0FFF.
	small bool
	// index is the trie's index array.
	index []uint16
	// data is the trie's values, ending with the high value and the error
	// value.
	data []uint32
}

// get returns c's value, as CodePointTrie::get32 does.
func (t *codePointTrie) get(c rune) uint32 {
	// The fast index covers the BMP, or U+0000..U+0FFF for a small trie;
	// past it come the error, the high value, then the small index.
	cp := uint32(c)
	fastMax := uint32(0xFFFF)
	if t.small {
		fastMax = 0xFFF
	}
	if cp <= fastMax {
		return t.at(uint32(t.index[cp>>6]) + cp&63)
	}
	if cp > 0x10FFFF {
		return t.data[len(t.data)-1]
	}
	if cp >= t.highStart {
		return t.data[len(t.data)-2]
	}
	return t.at(t.smallIndex(cp))
}

// at returns data[i], or the error value when i is out of range.
func (t *codePointTrie) at(i uint32) uint32 {
	if int(i) < len(t.data) {
		return t.data[i]
	}
	return t.data[len(t.data)-1]
}

// idx returns index[i], with ok false when i is out of range.
func (t *codePointTrie) idx(i uint32) (uint32, bool) {
	if int(i) < len(t.index) {
		return uint32(t.index[i]), true
	}
	return 0, false
}

// smallIndex is internal_small_index: the data position of a code point
// past the fast range and below highStart, through the three-level index.
func (t *codePointTrie) smallIndex(cp uint32) uint32 {
	// Read the first-level entry, after the BMP index for a Fast trie or the
	// small index for a Small one.
	errIdx := uint32(len(t.data) - 1)
	i1 := cp >> 14
	if t.small {
		i1 += 0x1000 >> 6
	} else {
		i1 += 0x10000>>6 - 0x10000>>14
	}
	i1v, ok := t.idx(i1)
	if !ok {
		return errIdx
	}
	i3Block, ok := t.idx(i1v + (cp>>9)&31)
	if !ok {
		return errIdx
	}

	// Read the data block, stored as 16 bits or, when the block's high bit is
	// set, as 18 bits packed in groups of eight.
	i3Pos := (cp >> 4) & 31
	var dataBlock uint32
	if i3Block&0x8000 == 0 {
		if dataBlock, ok = t.idx(i3Block + i3Pos); !ok {
			return errIdx
		}
	} else {
		i3Block = (i3Block & 0x7FFF) + (i3Pos &^ 7) + i3Pos>>3
		i3Pos &= 7
		hi, ok := t.idx(i3Block)
		if !ok {
			return errIdx
		}
		lo, ok := t.idx(i3Block + 1 + i3Pos)
		if !ok {
			return errIdx
		}
		dataBlock = (hi<<(2+2*i3Pos))&0x30000 | lo
	}
	return dataBlock + cp&15
}

// collationData is ICU4X's CollationData, the root's or a tailoring's: the
// trie from code points to CE32s and the tables special CE32s point into.
type collationData struct {
	trie     codePointTrie
	ces      []uint64
	ce32s    []uint32
	contexts []uint16
}

// collationReordering is ICU4X's CollationReordering, the permutation of
// primary lead bytes a locale's script order applies.
type collationReordering struct {
	minHighNoReorder uint32
	table            [256]byte
	ranges           []uint32
}

// collationTables is the decoded blob.
type collationTables struct {
	// nfd, scalars16 and scalars24 are the NFD decomposition data.
	nfd       codePointTrie
	scalars16 []uint16
	scalars24 []rune
	// jamo holds the CE32s of the Hangul Jamo block, U+1100..U+11FF.
	jamo []uint32
	// lastPrimaries holds the top primary of each max-variable group, its
	// high 16 bits.
	lastPrimaries []uint16
	// numericPrimary is the lead byte of numeric-mode primaries.
	numericPrimary uint8
	// root is the root collation.
	root collationData
	// tailorings, diacritics and reorderings are the distinct tables the
	// keys below index.
	tailorings  []collationData
	diacritics  [][]uint16
	reorderings []collationReordering
	// metadata maps "attribute/locale" to CollationMetadata bits; the other
	// maps take the identifiers with data to a table index.
	metadata     map[string]uint32
	tailoringOf  map[string]uint32
	diacriticsOf map[string]uint32
	reorderingOf map[string]uint32
}

// collation decodes the blob on first use.
var collation = sync.OnceValue(func() *collationTables {
	return decodeCollation(collationBlob)
})

// blobReader reads the blob's fields in order. The blob is built in, so a
// malformed one is a build defect and panics.
type blobReader struct {
	b []byte
}

// take returns the next n bytes.
func (r *blobReader) take(n int) []byte {
	if n > len(r.b) {
		panic("cldr: truncated collation data")
	}
	v := r.b[:n]
	r.b = r.b[n:]
	return v
}

func (r *blobReader) u8() uint8   { return r.take(1)[0] }
func (r *blobReader) u16() uint16 { return binary.LittleEndian.Uint16(r.take(2)) }
func (r *blobReader) u32() uint32 { return binary.LittleEndian.Uint32(r.take(4)) }

// count reads an array length.
func (r *blobReader) count() int { return int(r.u32()) }

func (r *blobReader) u16s() []uint16 {
	v := make([]uint16, r.count())
	for i := range v {
		v[i] = r.u16()
	}
	return v
}

func (r *blobReader) u32s() []uint32 {
	v := make([]uint32, r.count())
	for i := range v {
		v[i] = r.u32()
	}
	return v
}

func (r *blobReader) u64s() []uint64 {
	v := make([]uint64, r.count())
	for i := range v {
		v[i] = binary.LittleEndian.Uint64(r.take(8))
	}
	return v
}

// trie reads a CodePointTrie: high_start, shifted12_high_start,
// index3_null_offset, data_null_offset, null_value, the type, the index and
// the data. get needs only high_start, the type and the arrays.
func (r *blobReader) trie() codePointTrie {
	// Skip the null offsets and value, which get doesn't read.
	t := codePointTrie{highStart: r.u32()}
	r.take(2 + 2 + 4 + 4)
	t.small = r.u8() == 1
	t.index = r.u16s()
	t.data = r.u32s()
	if len(t.data) < 2 {
		panic("cldr: collation trie without high and error values")
	}
	return t
}

// collationData reads a CollationData: its trie, CEs, CE32s and contexts.
func (r *blobReader) collationData() collationData {
	return collationData{trie: r.trie(), ces: r.u64s(), ce32s: r.u32s(), contexts: r.u16s()}
}

// keys reads a key table: "attribute/locale" strings and their values.
func (r *blobReader) keys() map[string]uint32 {
	n := r.count()
	m := make(map[string]uint32, n)
	for range n {
		k := string(r.take(r.count()))
		m[k] = r.u32()
	}
	return m
}

// decodeCollation decodes the blob in the order collation_blob writes it.
func decodeCollation(b []byte) *collationTables {
	// Check the magic, then read the normalization and root tables.
	r := &blobReader{b: b}
	if string(r.take(16)) != "ICU4XCOLLATION24" {
		panic("cldr: collation data has the wrong magic")
	}
	t := &collationTables{nfd: r.trie()}

	// The decomposition supplements, jamo, and root collation data.
	r.u16() // passthrough_cap, which only the composing normalizer uses
	t.scalars16 = r.u16s()
	for _, s := range r.u32s() {
		t.scalars24 = append(t.scalars24, rune(s))
	}

	// The jamo CE32s, the special primaries and the root data.
	t.jamo = r.u32s()
	t.lastPrimaries = r.u16s()
	t.numericPrimary = r.u8()
	r.u16s() // compressible_bytes, which only sort keys use
	t.root = r.collationData()
	if len(t.jamo) != 256 || len(t.lastPrimaries) != 4 {
		panic("cldr: collation jamo or special primaries have the wrong size")
	}

	// Read the distinct tables, then the key tables.
	t.tailorings = make([]collationData, r.count())
	for i := range t.tailorings {
		t.tailorings[i] = r.collationData()
	}

	// Diacritics and reorderings.
	t.diacritics = make([][]uint16, r.count())
	for i := range t.diacritics {
		t.diacritics[i] = r.u16s()
	}
	t.reorderings = make([]collationReordering, r.count())
	for i := range t.reorderings {
		o := &t.reorderings[i]
		o.minHighNoReorder = r.u32()
		copy(o.table[:], r.take(256))
		o.ranges = r.u32s()
	}

	// The key tables, then the end of the blob.
	t.metadata = r.keys()
	t.tailoringOf = r.keys()
	t.diacriticsOf = r.keys()
	t.reorderingOf = r.keys()
	if len(r.b) != 0 {
		panic("cldr: collation data has trailing bytes")
	}
	return t
}

// lookup returns the value keys hold for attr at l, as ICU4X's baked
// provider loads it: the requested locale itself, then each locale of its
// script-priority fallback chain, keeping the attribute. at is the locale
// the value was found at.
func lookup(keys map[string]uint32, attr string, l Locale) (v uint32, at Locale, ok bool) {
	if v, ok = keys[attr+"/"+l.String()]; ok {
		return v, l, true
	}
	FallbackScript(l, func(c Locale) bool {
		v, ok = keys[attr+"/"+c.String()]
		at = c
		return !ok
	})
	return v, at, ok
}
