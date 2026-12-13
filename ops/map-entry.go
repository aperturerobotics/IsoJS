package ops

// MapEntry is one slot of a [MapData]; deleted slots stay as tombstones so
// iteration positions remain stable.
type MapEntry struct {
	Key     MapKey
	RawKey  Value
	Val     Value
	Deleted bool
}
