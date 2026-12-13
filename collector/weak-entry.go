package collector

// WeakEntry stores an entry in a WeakMap or WeakSet with a monotonic logical position.
type WeakEntry struct {
	// Key is the weakly held key object.
	Key Id
	// Val is the value held while the key is alive.
	Val Value
	// Live reports whether the entry has not been deleted.
	Live bool
	// Pos orders entries by insertion for incremental scans.
	Pos uint64
}
