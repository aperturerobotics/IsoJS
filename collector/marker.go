package collector

// marker performs incremental tri-color marking and Hayes ephemeron WeakMap
// tracing with color tables temporarily detached from Runtime.
type marker struct {
	rt       *Runtime
	marks    marks
	cells    []uint8
	strs     []uint8
	growLive []bool
	weak     *Weak
	work     int
}

// mark shades a single GC reference and accounts for one unit of tracing work.
func (m *marker) mark(r Ref) {
	// Dispatch by reference kind and shade white targets.
	m.work++
	switch r.Kind {
	case RefObj:
		idx := int(r.ID)
		if idx < len(m.marks.color) && m.marks.color[idx] == ColorWhite {
			m.marks.color[idx] = ColorGrey
			m.marks.grey = append(m.marks.grey, Id(r.ID))
		}
	case RefStr:
		m.markStr(StrId(r.ID))
	case RefAtom:
		idx := int(r.ID)
		if idx < len(m.rt.Strings.AtomStr) {
			m.markStr(m.rt.Strings.AtomStr[idx])
		}
	case RefCell:
		idx := int(r.ID)
		if idx < len(m.cells) && m.cells[idx] == ColorWhite {
			m.cells[idx] = ColorBlack
			if idx < len(m.rt.Cells) {
				v := m.rt.Cells[idx]
				switch v.Kind {
				case ValueObj:
					m.mark(ObjRef(Id(v.ID)))
				case ValueBig:
					if v.OnHeap {
						m.mark(ObjRef(Id(v.ID)))
					}
				case ValueStr:
					m.markStr(StrId(v.ID))
				}
			}
		}
	}
}

// markStr colors string s black and keeps its non-retired shared buffer live.
func (m *marker) markStr(s StrId) {
	// Skip strings outside the active color table or already marked.
	idx := int(s)
	if idx >= len(m.strs) || m.strs[idx] != ColorWhite {
		return
	}
	m.strs[idx] = ColorBlack
	g := int(m.rt.Strings.Bufs[idx].Grow)
	retired := m.rt.Strings.Gc.Deref().Retired
	if (g >= len(retired) || !retired[g]) && g < len(m.growLive) {
		m.growLive[g] = true
	}
}

// propagate drains write-barrier pending references, then traces grey objects
// and ephemerons up to budget. Returns true when marking is completely finished.
func (m *marker) propagate(budget int) bool {
	// Process references deferred by the heap write barrier first.
	pending := m.marks.pending
	m.marks.pending = nil
	for _, r := range pending {
		m.mark(r)
	}
	return m.trace(budget, m.rt.Heap.WeakEnabled)
}

// trace walks grey objects in bounded chunks and drains ephemeron work until
// budget is exhausted or nothing remains.
func (m *marker) trace(budget int, weak bool) bool {
	// Select bulk trace chunk size based on stress mode.
	chunkSize := Chunk
	if Stress() {
		chunkSize = StressChunk
	}
	heap := m.rt.Heap

	// Resume partial bulk traces before popping fresh grey objects.
	for m.work < budget {
		var (
			id   Id
			from int
		)
		if m.marks.resume != nil {
			id = m.marks.resume.id
			from = m.marks.resume.from
			m.marks.resume = nil
		} else if n := len(m.marks.grey); n > 0 {
			id = m.marks.grey[n-1]
			m.marks.grey = m.marks.grey[:n-1]
			from = 0
		} else {
			if m.ephemerons(budget) {
				continue
			}
			return true
		}

		// Objects already blackened by the write barrier only need weak-table registration.
		if m.marks.color[id] != ColorGrey {
			if weak && from == 0 {
				m.traced(id, heap.Get(int(id)))
			}
			continue
		}

		o := heap.Get(int(id))
		if from == 0 {
			m.work++
			if weak {
				m.traced(id, o)
			}
			o.Head(m.mark)
		}

		// Trace bulk slots in bounded slices so huge objects never stall a step.
		bulkLen := o.BulkLen()
		to := from + chunkSize
		if to > bulkLen {
			m.work += max(bulkLen-from, 0)
		} else {
			m.work += to - from
		}
		o.Bulk(from, to, m.mark)
		if to < bulkLen {
			m.marks.resume = &resumeCursor{id: id, from: to}
			continue
		}
		m.marks.color[id] = ColorBlack
	}

	return len(m.marks.grey) == 0 &&
		m.marks.resume == nil &&
		len(m.marks.pending) == 0 &&
		(m.weak == nil || m.weak.done())
}

// traced releases values parked under id and registers reached WeakMap/WeakSet tables.
func (m *marker) traced(id Id, o *Obj) {
	if m.weak != nil && len(m.weak.waiting) > 0 {
		m.weak.release(id)
	}
	if o.Kind == KindWeakMap || o.Kind == KindWeakSet {
		m.reachedWeak(id)
	}
}

// reachedWeak records a live weak table to be scanned during marking and swept afterward.
func (m *marker) reachedWeak(id Id) {
	if m.weak == nil {
		m.weak = &Weak{}
	}
	m.weak.tables = append(m.weak.tables, id)
}

// markVal marks a runtime Value or charges one work unit for non-heap primitives.
func (m *marker) markVal(v Value) {
	switch v.Kind {
	case ValueObj:
		m.mark(ObjRef(Id(v.ID)))
	case ValueBig:
		if v.OnHeap {
			m.mark(ObjRef(Id(v.ID)))
		} else {
			m.work++
		}
	case ValueStr:
		m.mark(StrRef(StrId(v.ID)))
	default:
		m.work++
	}
}

// ephemerons marks one released ephemeron value or scans the next slice of a
// live WeakMap. Returns true if any ephemeron work was performed.
func (m *marker) ephemerons(budget int) bool {
	// Return immediately when no weak tables were reached.
	if m.weak == nil {
		return false
	}
	// Mark released values one at a time so work stays bounded.
	if n := len(m.weak.released); n > 0 {
		node := m.weak.released[n-1]
		m.weak.released = m.weak.released[:n-1]
		pv := m.weak.parked[node-1]
		if pv.next != 0 {
			m.weak.released = append(m.weak.released, pv.next)
		}
		m.markVal(pv.val)
		return true
	}
	if m.weak.atTable < len(m.weak.tables) {
		m.scanWeak(budget)
		return true
	}
	return false
}

// scanWeak scans up to one chunk of entries from the current live WeakMap.
func (m *marker) scanWeak(budget int) {
	// Scan the active weak table in bounded chunks by logical entry position.
	if m.weak == nil {
		return
	}
	at := m.weak.atTable
	pos := m.weak.atPos
	id := m.weak.tables[at]

	// Choose a bounded chunk for this table and scan it.
	chunkSize := Chunk
	if Stress() {
		chunkSize = StressChunk
	}
	limit := min(chunkSize, max(budget-m.work, 1))
	o := m.rt.Heap.Get(int(id))
	n := 0
	if o.Kind == KindWeakMap && o.Weak != nil {
		n = o.Weak.ScanWeak(&pos, limit, m.ephemeron)
	}

	// Count the work and move to the next table once the current one is done.
	m.work += max(n, 1)
	if n == 0 {
		m.weak.atTable = at + 1
		m.weak.atPos = 0
	} else {
		m.weak.atPos = pos
	}
}

// ephemeron implements Hayes (1997): if the key is already marked, mark the value;
// if the key is white, park the value under the key until the key is traced.
func (m *marker) ephemeron(k Value, v Value) {
	// Primitive values and inline BigInts never need parking.
	parks := false
	switch v.Kind {
	case ValueObj, ValueStr:
		parks = true
	case ValueBig:
		parks = v.OnHeap
	}

	// Mark the value now when it cannot be parked.
	if !parks {
		return
	}
	if k.Kind != ValueObj {
		m.markVal(k)
		m.markVal(v)
		return
	}
	key := int(k.ID)
	if key >= len(m.marks.color) || m.marks.color[key] != ColorWhite || m.weak == nil {
		m.markVal(v)
		return
	}

	// Park the value on the key's wait list until the key is marked.
	if len(m.weak.waiting) == 0 {
		m.weak.waiting = make([]uint32, len(m.marks.color))
	}
	if key >= len(m.weak.waiting) {
		m.markVal(v)
		return
	}
	head := m.weak.waiting[key]
	m.weak.parked = append(m.weak.parked, parkedValue{val: v, next: head})
	m.weak.waiting[key] = uint32(len(m.weak.parked))
}

// roots marks all externally supplied roots at the start of a collection cycle.
func (m *marker) roots() {
	if m.rt.Roots != nil {
		m.rt.Roots(m.mark)
	}
}
