package collector

import "maps"

// WeakTable stores ephemeron entries for WeakMap and WeakSet objects.
type WeakTable struct {
	// Entries holds the entries in insertion order.
	Entries []WeakEntry
	// Live is the number of live entries.
	Live    int
	nextPos uint64
	index   map[Id]int
}

// NewWeakTable creates an empty WeakTable.
func NewWeakTable() *WeakTable {
	return &WeakTable{
		index: make(map[Id]int),
	}
}

// Set inserts or updates key -> val in the weak table.
func (w *WeakTable) Set(key Id, val Value) {
	// Create the index on first use and update the value when the key is present.
	if w.index == nil {
		w.index = make(map[Id]int)
	}
	if idx, ok := w.index[key]; ok {
		w.Entries[idx].Val = val
		return
	}
	pos := w.nextPos
	w.nextPos++
	w.index[key] = len(w.Entries)
	w.Entries = append(w.Entries, WeakEntry{
		Key:  key,
		Val:  val,
		Live: true,
		Pos:  pos,
	})
	w.Live++
}

// Delete removes key from the weak table, returning whether it was present.
func (w *WeakTable) Delete(key Id) bool {
	// Ignore a delete when there is no index or the key is absent.
	if w.index == nil {
		return false
	}
	idx, ok := w.index[key]
	if !ok {
		return false
	}
	w.Entries[idx].Live = false
	w.Entries[idx].Val = UndefValue()
	delete(w.index, key)
	w.Live--
	return true
}

// Get looks up key in the weak table.
func (w *WeakTable) Get(key Id) (Value, bool) {
	if w.index == nil {
		return UndefValue(), false
	}
	idx, ok := w.index[key]
	if !ok {
		return UndefValue(), false
	}
	return w.Entries[idx].Val, true
}

// Clone returns a deep copy of the weak table.
func (w *WeakTable) Clone() *WeakTable {
	if w == nil {
		return nil
	}
	idx := maps.Clone(w.index)
	if idx == nil {
		idx = make(map[Id]int)
	}
	return &WeakTable{
		Entries: append([]WeakEntry(nil), w.Entries...),
		Live:    w.Live,
		nextPos: w.nextPos,
		index:   idx,
	}
}

// findPos returns the first slice index with Pos >= pos using binary search.
func (w *WeakTable) findPos(pos uint64) int {
	lo, hi := 0, len(w.Entries)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if w.Entries[mid].Pos < pos {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo
}

// ScanWeak visits up to limit entries starting from logical position *pos.
// Returns the number of entries scanned.
func (w *WeakTable) ScanWeak(pos *uint64, limit int, fn func(key Value, val Value)) int {
	// Stop for an empty table or limit, then find the entry at the scan position.
	if w == nil || limit <= 0 {
		return 0
	}
	i := w.findPos(*pos)
	scanned := 0
	for i < len(w.Entries) && scanned < limit {
		e := w.Entries[i]
		*pos = e.Pos + 1
		scanned++
		if e.Live {
			fn(ObjValue(e.Key), e.Val)
		}
		i++
	}
	return scanned
}

// SweepWeak deletes entries whose keys fail keep(key), scanning up to limit slots from *pos.
// Returns the number of entries inspected.
func (w *WeakTable) SweepWeak(pos *uint64, limit int, keep func(key Id) bool) int {
	// Stop for an empty table or limit, then find the entry at the scan position.
	if w == nil || limit <= 0 {
		return 0
	}
	i := w.findPos(*pos)
	scanned := 0
	for i < len(w.Entries) && scanned < limit {
		e := &w.Entries[i]
		*pos = e.Pos + 1
		scanned++
		if e.Live && !keep(e.Key) {
			e.Live = false
			e.Val = UndefValue()
			delete(w.index, e.Key)
			w.Live--
		}
		i++
	}
	return scanned
}

// CompactWithin compacts tombstones when live entries are less than half the slice length.
func (w *WeakTable) CompactWithin(limit int) int {
	// Compact only when at most half of the entries are live and the table fits
	// the limit.
	if w == nil || w.Live*2 >= len(w.Entries) || len(w.Entries) == 0 {
		return 0
	}
	if len(w.Entries) > limit {
		return 0
	}
	out := w.Entries[:0]
	for _, e := range w.Entries {
		if e.Live {
			w.index[e.Key] = len(out)
			out = append(out, e)
		}
	}
	n := len(w.Entries)
	w.Entries = out
	return n
}
