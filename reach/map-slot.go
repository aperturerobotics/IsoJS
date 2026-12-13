package reach

// MapSlot is an optional key-value slot in a Map, Set, WeakMap, or WeakSet table.
type MapSlot struct {
	// Occupied is set when the slot holds an entry, and clear once it is deleted.
	Occupied bool
	// Key is the key of the entry.
	Key Value
	// Value is the value of the entry.
	Value Value
}
