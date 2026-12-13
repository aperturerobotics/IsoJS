package vm

import "math"

// MapKey is a canonical SameValueZero hash key for JS Map, Set, WeakMap, and WeakSet.
type MapKey struct {
	// Kind is the kind of the key's value.
	Kind ValueKind
	// Bits is the numeric payload of the key, such as the number's bits or the
	// object id.
	Bits uint64
	// Big is the decimal text of a host-created BigInt key.
	Big string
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
