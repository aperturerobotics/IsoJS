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
// A list filled through AppendZero instead starts its first chunk small and
// grows it to chunkLen, so a short list stays short; see AppendZero.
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
	if len(c.chunks) == i>>chunkBits {
		c.chunks = append(c.chunks, make([]T, 0, chunkLen))
	}
	last := &c.chunks[len(c.chunks)-1]
	*last = append(*last, x)
	c.n++
	return i
}

// firstChunkMin is the capacity AppendZero gives a new first chunk.
const firstChunkMin = 4

// AppendZero appends a zero element and returns its index and a pointer to
// it, as PushZero does, except that the first chunk starts at firstChunkMin
// elements and doubles up to chunkLen rather than being allocated whole. A
// list that stays short, such as a small Map's entries, then holds a few
// elements instead of a full chunk. Growing the first chunk moves its
// elements, so a caller must hold no pointer from At or AppendZero across an
// AppendZero, and must not mix it with Push or PushZero on one list.
// Indexing is unchanged: the first chunk still holds elements 0 through
// chunkLen-1, and later chunks are whole. Spare capacity is zero, as in
// PushZero: make and the copy in makeRoom leave it cleared.
func (c *chunkList[T]) AppendZero() (int, *T) {
	// Make room when the last chunk is full, then extend it by one slot.
	if len(c.chunks) == 0 || len(c.chunks[len(c.chunks)-1]) == cap(c.chunks[len(c.chunks)-1]) {
		c.makeRoom()
	}
	last := &c.chunks[len(c.chunks)-1]
	*last = (*last)[:len(*last)+1]
	c.n++
	return c.n - 1, &(*last)[len(*last)-1]
}

// makeRoom gives AppendZero a slot: it opens the first chunk at firstChunkMin
// elements, doubles a full first chunk up to chunkLen, and past the first
// chunk opens a whole one.
func (c *chunkList[T]) makeRoom() {
	switch {
	case len(c.chunks) == 0:
		c.chunks = append(c.chunks, make([]T, 0, firstChunkMin))
	case c.n < chunkLen:
		first := c.chunks[0]
		grown := make([]T, len(first), min(2*cap(first), chunkLen))
		copy(grown, first)
		c.chunks[0] = grown
	default:
		c.chunks = append(c.chunks, make([]T, 0, chunkLen))
	}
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

// clone returns a list holding a copy of every element in chunks of the
// same capacities, so later appends to either list never touch the other.
func (c *chunkList[T]) clone() chunkList[T] {
	// Copy each chunk into one of the same length and capacity.
	out := chunkList[T]{chunks: make([][]T, len(c.chunks)), n: c.n}
	for i, ch := range c.chunks {
		out.chunks[i] = append(make([]T, 0, cap(ch)), ch...)
	}
	return out
}

// Reset drops every element.
func (c *chunkList[T]) Reset() { c.chunks, c.n = nil, 0 }
