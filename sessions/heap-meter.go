package sessions

// HeapMeter tracks dynamic heap usage against max_heap_bytes.
type HeapMeter struct {
	// Limit is the most bytes the run may charge.
	Limit uint64
	// Charged is the bytes charged so far.
	Charged uint64
}
