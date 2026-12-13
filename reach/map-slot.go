package reach

// MapSlot is an optional key-value slot in a Map, Set, WeakMap, or WeakSet table.
type MapSlot struct {
	Occupied bool
	Key      Value
	Value    Value
}
