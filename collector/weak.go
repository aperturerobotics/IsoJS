package collector

// Weak tracks live WeakMap/WeakSet tables reached during a cycle and values
// waiting on currently-white keys (Hayes 1997 ephemeron algorithm).
type Weak struct {
	tables   []Id
	atTable  int
	atPos    uint64
	waiting  []uint32
	parked   []parkedValue
	released []uint32
}

func (w *Weak) release(id Id) {
	// Pop the waiting list head for this key and enqueue it for incremental marking.
	idx := int(id)
	if idx < len(w.waiting) && w.waiting[idx] != 0 {
		first := w.waiting[idx]
		w.waiting[idx] = 0
		w.released = append(w.released, first)
	}
}

func (w *Weak) done() bool {
	return len(w.released) == 0 && w.atTable >= len(w.tables)
}
