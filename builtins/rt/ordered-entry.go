package rt

// OrderedEntry holds a single live or deleted slot in an OrderedMap.
type OrderedEntry struct {
	Key     MapKey
	RawKey  Value
	Val     Value
	Deleted bool
}
