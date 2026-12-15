package vm

// chunkBits sizes a chunk: 1<<10 elements.
const chunkBits = 10

// chunkLen is the number of elements in one chunk.
const chunkLen = 1 << chunkBits

// chunkList is an append-only sequence stored in fixed capacity chunks.
//
// Growing it never copies an element, so a pointer from At stays valid until
// reset, and the memory held is the live elements plus at most one partly
// filled chunk. A plain appended slice grows by about 1.25x once large, so it
// allocates about five times its final size and copies every element at each
// growth. Element i lives at chunks[i>>chunkBits][i&(chunkLen-1)]; every chunk
// has capacity chunkLen and length equal to its filled slots, so indexing past
// the end panics like a slice index and appending never reallocates a chunk.
type chunkList[T any] struct {
	chunks [][]T
	n      int
}

// Len returns the number of elements pushed.
func (c *chunkList[T]) Len() int { return c.n }

// Push appends x and returns its index.
func (c *chunkList[T]) Push(x T) int {
	// Open a new chunk when the last one is full.
	i := c.n
	if i&(chunkLen-1) == 0 {
		c.chunks = append(c.chunks, make([]T, 0, chunkLen))
	}
	last := &c.chunks[len(c.chunks)-1]
	*last = append(*last, x)
	c.n++
	return i
}

// PushZero appends a zero element and returns its index and a pointer to
// it, so a caller fills a large element in place instead of copying one in.
// A chunk's spare capacity is zero: make cleared it and nothing writes past a
// chunk's length.
func (c *chunkList[T]) PushZero() (int, *T) {
	// Open a new chunk when the last one is full.
	i := c.n
	if i&(chunkLen-1) == 0 {
		c.chunks = append(c.chunks, make([]T, 0, chunkLen))
	}
	last := &c.chunks[len(c.chunks)-1]
	*last = (*last)[:len(*last)+1]
	c.n++
	return i, &(*last)[len(*last)-1]
}

// At returns a pointer to element i. It panics when i was never pushed.
func (c *chunkList[T]) At(i int) *T {
	return &c.chunks[i>>chunkBits][i&(chunkLen-1)]
}

// Reset drops every element.
func (c *chunkList[T]) Reset() { c.chunks, c.n = nil, 0 }
