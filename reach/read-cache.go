package reach

// ReadCache tracks cached and missing property reads.
type ReadCache struct {
	Table   []ReadEntry
	Missing []Value
}
