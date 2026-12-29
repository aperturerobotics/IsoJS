package vm

// fixedChunkList is an append-only sequence of fixed-capacity chunks stored as
// pointers to [chunkLen]T arrays. Because every chunk has compile-time length
// chunkLen, indexing c.chunks[i>>chunkBits][i&(chunkLen-1)] needs a single
// outer bounds check and a single 8-byte pointer load rather than a 24-byte
// slice header stride and inner length check.
//
// Growing never copies existing elements, so pointers returned by At stay
// valid until Reset. Chunks are carved from doubling batches up to
// chunkBatchMax elements to amortize allocations.
type fixedChunkList[T any] struct {
	// chunks holds pointers to each opened fixed-size chunk.
	chunks []*[chunkLen]T
	// n is the total number of pushed elements.
	n int
	// spare holds unopened zeroed chunks from the most recent batch.
	spare [][chunkLen]T
	// batch is the chunk count of the next batch, or 0 for 1 chunk.
	batch int
}

// addChunk opens the next fixed-size chunk, allocating a new batch when spare
// is empty. Kept out of line so Push and PushZero stay within the inliner budget.
//
//go:noinline
func (c *fixedChunkList[T]) addChunk() {
	// Allocate the next batch of zeroed chunks when spare is exhausted.
	if len(c.spare) == 0 {
		n := max(c.batch, 1)
		c.spare = make([][chunkLen]T, n)
		c.batch = min(2*n, chunkBatchMax/chunkLen)
	}

	// Take the first chunk from spare.
	c.chunks = append(c.chunks, &c.spare[0])
	c.spare = c.spare[1:]
}

// Len returns the number of elements pushed.
func (c *fixedChunkList[T]) Len() int { return c.n }

// Push appends x and returns its index.
func (c *fixedChunkList[T]) Push(x T) int {
	// Open a new chunk at chunk boundaries, then store x and advance length.
	i := c.n
	if i&(chunkLen-1) == 0 {
		c.addChunk()
	}
	c.chunks[i>>chunkBits][i&(chunkLen-1)] = x
	c.n = i + 1
	return i
}

// PushZero appends a zero element and returns its index and pointer.
func (c *fixedChunkList[T]) PushZero() (int, *T) {
	i := c.n
	if i&(chunkLen-1) == 0 {
		c.addChunk()
	}
	c.n = i + 1
	return i, &c.chunks[i>>chunkBits][i&(chunkLen-1)]
}

// tryPushZero appends a zero element when the current chunk has room, and
// otherwise reports false without modifying the list.
func (c *fixedChunkList[T]) tryPushZero() (int, *T, bool) {
	i := c.n
	if i&(chunkLen-1) == 0 {
		return 0, nil, false
	}
	c.n = i + 1
	return i, &c.chunks[i>>chunkBits][i&(chunkLen-1)], true
}

// At returns a pointer to element i.
func (c *fixedChunkList[T]) At(i int) *T {
	return &c.chunks[i>>chunkBits][i&(chunkLen-1)]
}

// clone returns a deep copy whose chunks are carved from a single batch.
func (c *fixedChunkList[T]) clone() fixedChunkList[T] {
	// Copy every chunk into one contiguous batch.
	out := fixedChunkList[T]{chunks: make([]*[chunkLen]T, len(c.chunks)), n: c.n}
	if len(c.chunks) == 0 {
		return out
	}
	block := make([][chunkLen]T, len(c.chunks))
	for i, ch := range c.chunks {
		block[i] = *ch
		out.chunks[i] = &block[i]
	}
	return out
}

// Reset drops every element and chunk.
func (c *fixedChunkList[T]) Reset() { *c = fixedChunkList[T]{} }
