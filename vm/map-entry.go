package vm

// MapEntry stores a single entry inside an OrderedMap.
type MapEntry struct {
	MapKey  MapKey
	Key     Value
	Val     Value
	Deleted bool
}
