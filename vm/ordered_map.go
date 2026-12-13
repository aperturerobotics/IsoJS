package vm

import "math"

// MapKey is a canonical SameValueZero hash key for JS Map, Set, WeakMap, and WeakSet.
type MapKey struct {
	Kind ValueKind
	Bits uint64
	Big  string
}

// CanonicalMapKey computes the SameValueZero key for v.
func CanonicalMapKey(v Value) MapKey {
	switch v.Kind {
	case KindUndef, KindNull, KindUninit:
		return MapKey{Kind: v.Kind}
	case KindBool:
		var b uint64
		if v.Bool {
			b = 1
		}
		return MapKey{Kind: KindBool, Bits: b}
	case KindNum:
		if math.IsNaN(v.Num) {
			return MapKey{Kind: KindNum, Bits: 0x7ff8000000000000}
		}
		if v.Num == 0 {
			return MapKey{Kind: KindNum, Bits: 0}
		}
		return MapKey{Kind: KindNum, Bits: math.Float64bits(v.Num)}
	case KindBig:
		if v.Big != nil {
			return MapKey{Kind: KindBig, Big: v.Big.String()}
		}
		return MapKey{Kind: KindBig, Bits: uint64(v.Obj)}
	case KindStr:
		return MapKey{Kind: KindStr, Bits: uint64(v.Str)}
	case KindSym:
		return MapKey{Kind: KindSym, Bits: uint64(v.Sym)}
	case KindObj:
		return MapKey{Kind: KindObj, Bits: uint64(v.Obj)}
	default:
		return MapKey{Kind: v.Kind}
	}
}

// MakeMapKey is an alias of CanonicalMapKey.
func MakeMapKey(v Value) MapKey { return CanonicalMapKey(v) }

// MapKey returns the SameValueZero key for val. Unlike CanonicalMapKey it keys
// strings and BigInts by content, so equal values allocated separately match.
func (v *Vm) MapKey(val Value) MapKey {
	switch val.Kind {
	case KindStr:
		return MapKey{Kind: KindStr, Big: v.Atoms.Get(val.Str)}
	case KindBig:
		return MapKey{Kind: KindBig, Big: v.BigOf(val).String()}
	default:
		return CanonicalMapKey(val)
	}
}

// MapEntry stores a single entry inside an OrderedMap.
type MapEntry struct {
	MapKey  MapKey
	Key     Value
	Val     Value
	Deleted bool
}

// OrderedMap preserves insertion order with O(1) lookup, insertion, and deletion.
// The zero value is an empty map ready to use.
type OrderedMap struct {
	Entries []MapEntry
	Index   map[MapKey]int
	Live    int
}

// NewOrderedMap allocates an empty OrderedMap.
func NewOrderedMap() *OrderedMap {
	return &OrderedMap{Index: make(map[MapKey]int)}
}

// Get returns the value for key if present.
func (m *OrderedMap) Get(key MapKey) (Value, bool) {
	if idx, ok := m.Index[key]; ok {
		return m.Entries[idx].Val, true
	}
	return UndefValue(), false
}

// Has reports whether key is present.
func (m *OrderedMap) Has(key MapKey) bool {
	_, ok := m.Index[key]
	return ok
}

// Set inserts or updates key with entryKey and val.
func (m *OrderedMap) Set(key MapKey, entryKey Value, val Value) {
	// Update existing entry in place to preserve insertion order.
	if idx, ok := m.Index[key]; ok {
		m.Entries[idx].Val = val
		return
	}
	if m.Index == nil {
		m.Index = make(map[MapKey]int)
	}
	m.Index[key] = len(m.Entries)
	m.Entries = append(m.Entries, MapEntry{MapKey: key, Key: entryKey, Val: val})
	m.Live++
}

// Len returns the number of live entries.
func (m *OrderedMap) Len() int { return m.Live }

// NextEntry returns the first live entry at or after *pos and advances *pos
// past it. Entries appended during iteration are visited; ok is false once
// the end is reached. A cleared map restarts positions from zero, so cursors
// beyond the end simply report completion.
func (m *OrderedMap) NextEntry(pos *int) (key, val Value, ok bool) {
	for *pos < len(m.Entries) {
		e := &m.Entries[*pos]
		*pos++
		if !e.Deleted {
			return e.Key, e.Val, true
		}
	}
	return UndefValue(), UndefValue(), false
}

// Delete removes key if present, returning whether it existed.
func (m *OrderedMap) Delete(key MapKey) bool {
	// Look up the slot and mark it as a tombstone if present.
	idx, ok := m.Index[key]
	if !ok {
		return false
	}
	delete(m.Index, key)
	m.Entries[idx].Deleted = true
	m.Entries[idx].Key = UndefValue()
	m.Entries[idx].Val = UndefValue()
	m.Live--
	return true
}

// Clear removes all entries.
func (m *OrderedMap) Clear() {
	m.Entries = nil
	clear(m.Index)
	m.Live = 0
}

// LiveKeys returns all non-deleted keys in insertion order.
func (m *OrderedMap) LiveKeys() []Value {
	out := make([]Value, 0, m.Live)
	for _, e := range m.Entries {
		if !e.Deleted {
			out = append(out, e.Key)
		}
	}
	return out
}

// LiveEntries returns all non-deleted (key, value) pairs in insertion order.
func (m *OrderedMap) LiveEntries() []MapEntry {
	out := make([]MapEntry, 0, m.Live)
	for _, e := range m.Entries {
		if !e.Deleted {
			out = append(out, e)
		}
	}
	return out
}

// Compact drops deleted tombstones when they exceed half the backing slice.
func (m *OrderedMap) Compact() {
	// Skip compaction unless tombstones exceed half of a non-trivial slice.
	if len(m.Entries) <= 16 || m.Live*2 >= len(m.Entries) {
		return
	}

	// Rebuild dense entries slice and refresh index map.
	kept := make([]MapEntry, 0, m.Live)
	clear(m.Index)
	for _, e := range m.Entries {
		if !e.Deleted {
			m.Index[e.MapKey] = len(kept)
			kept = append(kept, e)
		}
	}
	m.Entries = kept
}
