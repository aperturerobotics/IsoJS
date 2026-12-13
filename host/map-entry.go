package host

// MapEntry is one live entry of a Map, Set, WeakMap or WeakSet.
type MapEntry struct {
	// Key is the entry key.
	Key Value
	// Value is the entry value.
	Value Value
}
