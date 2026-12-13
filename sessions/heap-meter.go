package sessions

// HeapMeter tracks dynamic heap usage against max_heap_bytes.
type HeapMeter struct {
	Limit   uint64
	Charged uint64
}
