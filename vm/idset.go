package vm

// IdSet is a set of object ids for one walk over the heap, such as a JSON
// serialization counting repeat visits. It is an open addressing table of
// id+1 values, zero marking an empty slot, probed linearly from a
// multiplicative hash and doubled when half full: an add hashes one word and
// usually touches one slot, where a Go map hashes through the runtime. The
// zero IdSet is empty and ready to use. It never shrinks or removes ids, and
// holds only heap object ids: NoID's key would wrap to the empty marker.
type IdSet struct {
	slots []uint32
	// shift turns the 32 bit hash into a slot index.
	shift uint8
	n     int
}

// Add inserts id and reports whether it was absent.
func (s *IdSet) Add(id Id) bool {
	// Keep the table at most half full so probes stay short.
	if 2*(s.n+1) > len(s.slots) {
		s.grow()
	}

	// Probe from the hashed slot to id or the first empty slot.
	key, mask := uint32(id)+1, len(s.slots)-1
	for i := int((uint32(id) * 0x9E3779B1) >> s.shift); ; i = (i + 1) & mask {
		switch s.slots[i] {
		case key:
			return false
		case 0:
			s.slots[i] = key
			s.n++
			return true
		}
	}
}

// Reset empties the set for another walk. It keeps the smallest table, and a
// larger one when the last walk filled at least an eighth of it, so clearing
// costs at most eight slots per id that walk added, and otherwise drops it,
// so a small walk after a large one never clears a large table.
func (s *IdSet) Reset() {
	if s.n == 0 {
		return
	}
	if len(s.slots) > idSetMin && 8*s.n < len(s.slots) {
		*s = IdSet{}
		return
	}
	clear(s.slots)
	s.n = 0
}

// idSetMin is the size of the smallest table.
const idSetMin = 64

// grow doubles the table, starting at idSetMin slots, and reinserts every id.
func (s *IdSet) grow() {
	// Size the new table, then move every held id into it.
	old := s.slots
	size, shift := idSetMin, uint8(32-6)
	if len(old) != 0 {
		size, shift = 2*len(old), s.shift-1
	}
	slots := make([]uint32, size)
	mask := size - 1
	for _, key := range old {
		if key == 0 {
			continue
		}
		i := int(((key - 1) * 0x9E3779B1) >> shift)
		for slots[i] != 0 {
			i = (i + 1) & mask
		}
		slots[i] = key
	}
	s.slots, s.shift = slots, shift
}
