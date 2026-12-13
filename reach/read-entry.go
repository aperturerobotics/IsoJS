package reach

// ReadEntry is a cached property read entry.
type ReadEntry struct {
	// Receiver is the value the property was read from.
	Receiver Value
	// Value is the value the read returned.
	Value Value
}
