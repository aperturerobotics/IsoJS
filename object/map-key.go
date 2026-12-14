package object

import (
	"math"

	"github.com/aperturerobotics/isojs/value"
)

// MapKeyKind is the type tag of a MapKey.
type MapKeyKind uint8

// Map key kinds.
const (
	// MapKeyUndef is the key undefined.
	MapKeyUndef MapKeyKind = iota
	// MapKeyNull is the key null.
	MapKeyNull
	// MapKeyBool is a boolean key.
	MapKeyBool
	// MapKeyNum is a number key.
	MapKeyNum
	// MapKeyStr is a string key.
	MapKeyStr
	// MapKeyObj is an object key.
	MapKeyObj
	// MapKeySym is a symbol key.
	MapKeySym
)

// canonicalNaN is the bit pattern every NaN key is stored as.
const canonicalNaN uint64 = 0x7ff8000000000000

// MapKey is a Map or Set key under SameValueZero: strings compare by their
// interned atom and numbers by normalized bits. It is comparable and used
// directly as a Go map key.
type MapKey struct {
	// Kind is which type of key this is.
	Kind MapKeyKind
	// Bits is the payload: the boolean (0 or 1), the number's bits, the atom,
	// the object id, or the symbol.
	Bits uint64
}

// MapKeyUndefVal returns the key for undefined.
func MapKeyUndefVal() MapKey { return MapKey{Kind: MapKeyUndef} }

// MapKeyNullVal returns the key for null.
func MapKeyNullVal() MapKey { return MapKey{Kind: MapKeyNull} }

// MapKeyBoolVal returns the key for a boolean.
func MapKeyBoolVal(b bool) MapKey {
	if b {
		return MapKey{Kind: MapKeyBool, Bits: 1}
	}
	return MapKey{Kind: MapKeyBool}
}

// MapKeyNumBits returns the key for a number's bits, normalizing -0 to +0
// and every NaN to the canonical quiet NaN.
func MapKeyNumBits(bits uint64) MapKey {
	return MapKeyNumVal(math.Float64frombits(bits))
}

// MapKeyNumVal returns the key for a number, normalizing -0 to +0 and every
// NaN to the canonical quiet NaN.
func MapKeyNumVal(n float64) MapKey {
	switch {
	case math.IsNaN(n):
		return MapKey{Kind: MapKeyNum, Bits: canonicalNaN}
	case n == 0:
		return MapKey{Kind: MapKeyNum}
	default:
		return MapKey{Kind: MapKeyNum, Bits: math.Float64bits(n)}
	}
}

// MapKeyStrVal returns the key for a string by its atom.
func MapKeyStrVal(a Atom) MapKey { return MapKey{Kind: MapKeyStr, Bits: uint64(a)} }

// MapKeyObjVal returns the key for an object.
func MapKeyObjVal(id value.Id) MapKey { return MapKey{Kind: MapKeyObj, Bits: uint64(id)} }

// MapKeySymVal returns the key for a symbol.
func MapKeySymVal(s uint32) MapKey { return MapKey{Kind: MapKeySym, Bits: uint64(s)} }

// sparse holds the logical positions of a map whose compaction left gaps
// between them.
type sparse struct {
	// positions has one per entry, increasing.
	positions []uint64
	// next is the position the next inserted entry gets.
	next uint64
}

// RestoreOrderedMap rebuilds a map from live entries at their logical
// positions, their keys in the same order, and end, the position the next
// insert gets. It returns false if the positions do not increase below end.
func RestoreOrderedMap(end uint64, entries []PositionedEntry, keys []MapKey) (*OrderedMap, bool) {
	// Validate that positions strictly increase and stay below end.
	for i := 1; i < len(entries); i++ {
		if entries[i-1].Pos >= entries[i].Pos {
			return nil, false
		}
	}
	if len(entries) > 0 && entries[len(entries)-1].Pos >= end {
		return nil, false
	}

	// Build storage, index, and positions.
	m := NewOrderedMap()
	positions := make([]uint64, len(entries))
	m.entries = make([]MapEntry, len(entries))
	for i, e := range entries {
		positions[i] = e.Pos
		m.entries[i] = MapEntry{Key: e.Key, Val: e.Val, Live: true}
	}
	for i := 0; i < len(keys) && i < len(entries); i++ {
		m.index[keys[i]] = uint32(i)
	}
	m.Live = len(entries)
	m.place(positions, end)
	return m, true
}

// minCompactTombstones is the fewest tombstones that trigger compaction, so
// small maps do not compact on every delete.
const minCompactTombstones = 32
