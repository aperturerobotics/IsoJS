package object

import (
	"iter"
	"slices"
	"sort"

	"github.com/aperturerobotics/isojs/value"
)

// OrderedMap is an insertion-ordered hash map. Each entry has a logical
// position, numbered in insertion order and never reused, and iterators hold
// logical positions, so they stay valid across deletes, inserts, Clear, and
// compaction. A delete leaves a tombstone; once tombstones outnumber live
// entries they are dropped.
type OrderedMap struct {
	entries []MapEntry
	// base is the logical position of entries[0] while sparse is nil.
	base   uint64
	sparse *sparse
	// index maps a key to its slot plus shift (wrapping), so dropping entries
	// off the front leaves the index as it is.
	index map[MapKey]uint32
	shift uint32
	// Live is the number of live entries.
	Live int
}

// NewOrderedMap returns an empty map.
func NewOrderedMap() *OrderedMap {
	return &OrderedMap{index: make(map[MapKey]uint32)}
}

// Clone returns an independent copy of m, or nil for nil.
func (m *OrderedMap) Clone() *OrderedMap {
	// Deep-copy entries, optional sparse positions, and the key index.
	if m == nil {
		return nil
	}
	out := *m
	out.entries = slices.Clone(m.entries)
	if m.sparse != nil {
		out.sparse = &sparse{positions: slices.Clone(m.sparse.positions), next: m.sparse.next}
	}
	out.index = make(map[MapKey]uint32, len(m.index))
	for k, v := range m.index {
		out.index[k] = v
	}
	return &out
}

// Slots returns the storage, tombstones included, for tracing it a range at
// a time. A delete may compact it, so callers must finish a trace before
// writing to the map.
func (m *OrderedMap) Slots() []MapEntry { return m.entries }

// Iter yields the live entries in insertion order.
func (m *OrderedMap) Iter() iter.Seq2[value.Value, value.Value] {
	return func(yield func(value.Value, value.Value) bool) {
		for i := range m.entries {
			e := m.entries[i]
			if e.Live && !yield(e.Key, e.Val) {
				return
			}
		}
	}
}

// Positioned yields the live entries in insertion order with their logical
// positions.
func (m *OrderedMap) Positioned() iter.Seq[PositionedEntry] {
	return func(yield func(PositionedEntry) bool) {
		for i := range m.entries {
			e := m.entries[i]
			if e.Live && !yield(PositionedEntry{Pos: m.position(i), Key: e.Key, Val: e.Val}) {
				return
			}
		}
	}
}

// End returns the logical position the next inserted entry gets.
func (m *OrderedMap) End() uint64 {
	if m.sparse != nil {
		return m.sparse.next
	}
	return m.base + uint64(len(m.entries))
}

// NextEntry returns the first live entry at logical position *at or after,
// and moves *at just past it. It returns false at the end.
func (m *OrderedMap) NextEntry(at *uint64) (k, v value.Value, ok bool) {
	// Fast path: the next entry is usually the one right after the last.
	if m.sparse == nil && *at >= m.base {
		if i := *at - m.base; i < uint64(len(m.entries)) && m.entries[i].Live {
			*at++
			return m.entries[i].Key, m.entries[i].Val, true
		}
	}
	return m.seek(at)
}

// seek is NextEntry's slow path.
func (m *OrderedMap) seek(at *uint64) (k, v value.Value, ok bool) {
	for i := m.slotAt(*at); i < len(m.entries); i++ {
		if e := m.entries[i]; e.Live {
			*at = m.position(i) + 1
			return e.Key, e.Val, true
		}
	}
	return value.Undef(), value.Undef(), false
}

// position returns the logical position of storage slot i.
func (m *OrderedMap) position(i int) uint64 {
	if m.sparse != nil {
		return m.sparse.positions[i]
	}
	return m.base + uint64(i)
}

// Get returns the value for key and whether it is present.
func (m *OrderedMap) Get(key MapKey) (value.Value, bool) {
	// Resolve the index slot using wrapping shift arithmetic.
	i, ok := m.index[key]
	if !ok {
		return value.Undef(), false
	}
	e := m.entries[i-m.shift]
	if !e.Live {
		return value.Undef(), false
	}
	return e.Val, true
}

// Has reports whether key is present.
func (m *OrderedMap) Has(key MapKey) bool {
	_, ok := m.index[key]
	return ok
}

// Set sets key's value, or appends k and v as a new entry if key is absent.
// A new numeric key -0 is stored as +0.
func (m *OrderedMap) Set(key MapKey, k, v value.Value) {
	// Lazily allocate the key index on first insert.
	if m.index == nil {
		m.index = make(map[MapKey]uint32)
	}

	// Existing key: replace its value in place.
	if i, ok := m.index[key]; ok {
		if e := &m.entries[i-m.shift]; e.Live {
			e.Val = v
		}
		return
	}

	// New key: append it at the next logical position.
	m.index[key] = uint32(len(m.entries)) + m.shift
	if k.Kind == value.KindNum && k.Num == 0 {
		k.Num = 0
	}
	m.entries = append(m.entries, MapEntry{Key: k, Val: v, Live: true})
	if m.sparse != nil {
		m.sparse.positions = append(m.sparse.positions, m.sparse.next)
		m.sparse.next++
	}
	m.Live++
}

// Delete removes key and reports whether it was present. It compacts the
// storage once tombstones outnumber max(live, minCompactTombstones).
func (m *OrderedMap) Delete(key MapKey) bool {
	// Look the key up in the index and drop it, leaving a tombstone.
	i, ok := m.index[key]
	if !ok {
		return false
	}
	delete(m.index, key)
	m.entries[i-m.shift] = MapEntry{}
	m.Live--
	if len(m.entries)-m.Live > max(m.Live, minCompactTombstones) {
		m.compact()
	}
	return true
}

// slotAt returns the storage index of the first slot at logical position at
// or after.
func (m *OrderedMap) slotAt(at uint64) int {
	var i uint64
	if m.sparse != nil {
		i = uint64(sort.Search(len(m.sparse.positions), func(j int) bool { return m.sparse.positions[j] >= at }))
	} else if at > m.base {
		i = at - m.base
	}
	return int(min(i, uint64(len(m.entries))))
}

// Scan passes each live entry among up to limit storage slots from logical
// position *at on to f, and moves *at past them. It returns how many slots
// it looked at, 0 at the end. Logical positions survive deletes and
// compaction, so a collector can scan a WeakMap a part at a time while the
// program changes it.
func (m *OrderedMap) Scan(at *uint64, limit int, f func(k, v value.Value)) int {
	from, to := m.scanRange(*at, limit)
	for _, e := range m.entries[from:to] {
		if e.Live {
			f(e.Key, e.Val)
		}
	}
	if to > from {
		*at = m.position(to-1) + 1
	}
	return to - from
}

// SweepWeak is Scan for a collector's weak sweep: it deletes each entry whose
// object key is not live, leaving the tombstones to CompactWithin, a later
// CompactBeforeGrowing, or a delete. It returns how many slots it looked at,
// 0 at the end.
func (m *OrderedMap) SweepWeak(at *uint64, limit int, live func(value.Id) bool) int {
	from, to := m.scanRange(*at, limit)
	for i := from; i < to; i++ {
		e := &m.entries[i]
		if e.Live && e.Key.Kind == value.KindObj && !live(e.Key.Obj) {
			delete(m.index, MapKeyObjVal(e.Key.Obj))
			*e = MapEntry{}
			m.Live--
		}
	}
	if to > from {
		*at = m.position(to-1) + 1
	}
	return to - from
}

// scanRange returns the storage range of up to n slots from logical
// position at.
func (m *OrderedMap) scanRange(at uint64, n int) (from, to int) {
	// Find the first slot and clamp the end to n slots from it.
	from = m.slotAt(at)
	if n <= 0 {
		return from, from
	}
	to = len(m.entries)
	if n < to-from {
		to = from + n
	}
	return from, to
}

// CompactBeforeGrowing is called before an insert into a weak table: if the
// storage is full and tombstones are most of it, it compacts rather than
// letting the storage grow.
func (m *OrderedMap) CompactBeforeGrowing() {
	if len(m.entries) == cap(m.entries) && len(m.entries)-m.Live > max(m.Live, minCompactTombstones) {
		m.compact()
	}
}

// CompactWithin compacts the storage, as a delete would, if tombstones are
// most of it and doing so touches at most limit slots. It returns how many
// slots it touched.
func (m *OrderedMap) CompactWithin(limit int) int {
	n := len(m.entries)
	if n-m.Live <= max(m.Live, minCompactTombstones) || n > limit {
		return 0
	}
	m.compact()
	return n
}

// Clear removes every entry. Entries added afterwards follow every position
// handed out before, so iterators continue with them.
func (m *OrderedMap) Clear() {
	// Drop every slot and index entry, then restart the positions at the end.
	end := m.End()
	clear(m.entries)
	m.entries = m.entries[:0]
	clear(m.index)
	m.Live = 0
	m.place(nil, end)
}

// compact drops tombstones while keeping each survivor's logical position.
// When few tombstones lie behind the leading run, it drops only that run,
// moving the rest down without touching the index.
func (m *OrderedMap) compact() {
	// Count the leading tombstones.
	end := m.End()
	front := 0
	for front < len(m.entries) && !m.entries[front].Live {
		front++
	}

	// Fast path: drain the leading tombstones and shift the index base.
	if len(m.entries)-m.Live-front <= max(m.Live, minCompactTombstones)/2 {
		n := copy(m.entries, m.entries[front:])
		clear(m.entries[n:])
		m.entries = m.entries[:n]
		m.shift += uint32(front)
		if s := m.sparse; s != nil {
			m.sparse = nil
			k := copy(s.positions, s.positions[front:])
			m.place(s.positions[:k], end)
		} else {
			m.base += uint64(front)
		}
		return
	}

	// Full compaction: keep live entries in order, recording their positions.
	old := m.sparse
	m.sparse = nil
	slots := make([]uint32, len(m.entries))
	positions := make([]uint64, 0, m.Live)
	kept := 0
	for i := range m.entries {
		slots[i] = uint32(kept)
		if e := m.entries[i]; e.Live {
			m.entries[kept] = e
			if old != nil {
				positions = append(positions, old.positions[i])
			} else {
				positions = append(positions, m.base+uint64(i))
			}
			kept++
		}
	}
	clear(m.entries[kept:])
	m.entries = m.entries[:kept]

	// Remap the index to the new slots.
	for k, i := range m.index {
		m.index[k] = slots[i-m.shift]
	}
	m.shift = 0
	m.place(positions, end)
}

// place gives the entries these increasing logical positions below end, the
// position the next insert gets.
func (m *OrderedMap) place(positions []uint64, end uint64) {
	switch {
	case len(positions) == 0:
		m.base = end
		m.sparse = nil
	case positions[0]+uint64(len(positions)) == end:
		m.base = positions[0]
		m.sparse = nil
	default:
		m.sparse = &sparse{positions: positions, next: end}
	}
}
