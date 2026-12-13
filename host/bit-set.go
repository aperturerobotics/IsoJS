package host

// BitSet is a compact, bounds-checked set of the integers below its length.
type BitSet struct {
	words []uint64
	len   int
}

// NewBitSet returns an empty set over [0, length).
func NewBitSet(length int) BitSet {
	length = max(length, 0)
	words := make([]uint64, (length+wordMask)/bitsPerWord)
	// Padding bits past length start set, so Insert needs one bounds check.
	if rem := length & wordMask; rem != 0 {
		words[len(words)-1] = ^uint64(0) << rem
	}
	return BitSet{words: words, len: length}
}

// Len returns the set's length.
func (b *BitSet) Len() int { return b.len }

// Get reports whether i is in the set.
func (b *BitSet) Get(i int) bool {
	return i >= 0 && i < b.len && b.words[i>>wordShift]&(1<<(i&wordMask)) != 0
}

// Insert adds i, reporting whether it is in range and was not in the set yet.
func (b *BitSet) Insert(i int) bool {
	// Ignore out of range indices, then set the bit and report whether it was newly set.
	if i < 0 || i>>wordShift >= len(b.words) {
		return false
	}
	word := &b.words[i>>wordShift]
	mask := uint64(1) << (i & wordMask)
	if *word&mask != 0 {
		return false
	}
	*word |= mask
	return true
}
