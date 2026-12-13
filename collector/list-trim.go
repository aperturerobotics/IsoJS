package collector

// ListTrim incrementally scans a flat arena's trailing free slots and rebuilds
// its free list in descending order (so Pop reuses the lowest slots first).
// Every free slot resides in exactly one of old[front:back], the rebuilt free
// list, or the trailing run [lo, hi). Live slot IDs never move.
type ListTrim[T SlotID] struct {
	old      []T
	front    int
	back     int
	lo       int
	hi       int
	scanning bool
	free     int
}

// take pops a free slot while trimming runs: first from old[front:back], then
// from the rebuilt free list, then from the bottom of [lo, hi).
func (t *ListTrim[T]) take(free *[]T, isFree func(int) bool) (T, bool) {
	// Drain still-free slots below lo from the front of old.
	for t.front < t.back {
		id := t.old[t.front]
		t.front++
		idx := int(id)
		if idx < t.lo && isFree(idx) {
			if t.free > 0 {
				t.free--
			}
			return id, true
		}
	}

	// Fall back to the rebuilt free list or claim the bottom of the trailing run.
	var id T
	if n := len(*free); n > 0 {
		id = (*free)[n-1]
		*free = (*free)[:n-1]
	} else if t.lo < t.hi {
		t.scanning = false
		id = T(t.lo)
		t.lo++
	} else {
		return id, false
	}
	if t.free > 0 {
		t.free--
	}
	return id, true
}

// advance performs bounded tail scanning and free-list rebuilding within budget.
// Returns true once scanning and draining finish (and any un-truncated tail slots
// after arena growth have been returned to free).
func (t *ListTrim[T]) advance(
	free *[]T,
	floor int,
	arenaLen int,
	work *int,
	budget int,
	isFree func(int) bool,
) bool {
	// Stop scanning when the trim has not reached the end of the arena.
	if t.hi != arenaLen {
		t.scanning = false
	}

	// Scan downward from lo to discover the contiguous free tail above floor.
	for t.scanning && *work < budget {
		if t.lo > floor && isFree(t.lo-1) {
			t.lo--
			*work++
		} else {
			t.scanning = false
		}
	}

	// Drain old from back to front into free so lower IDs end up on top of the stack.
	if !t.scanning {
		for t.back > t.front && *work < budget {
			t.back--
			id := t.old[t.back]
			idx := int(id)
			if idx < t.lo && isFree(idx) {
				*free = append(*free, id)
				*work += MoveWork
			}
			*work++
		}
		if t.back == t.front && cap(t.old) > 0 {
			t.old = nil
		}
	}

	// If the arena grew past hi while a tail run remained, return those slots to free.
	if t.hi != arenaLen {
		for t.hi > t.lo && *work < budget {
			t.hi--
			if isFree(t.hi) {
				*free = append(*free, T(t.hi))
				*work += MoveWork
			}
			*work++
		}
		return !t.scanning && t.back == t.front && t.hi == t.lo
	}
	return !t.scanning && t.back == t.front
}
