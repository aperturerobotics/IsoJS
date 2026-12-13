package reach

// ReadCache tracks cached and missing property reads.
type ReadCache struct {
	// Table is the property reads cached by receiver.
	Table []ReadEntry
	// Missing is the values held for reads that found no entry.
	Missing []Value
}
