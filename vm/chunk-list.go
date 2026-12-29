package vm

// chunkBits sizes a chunk: 1<<7 elements, 11 KB of 88 byte objects.
//
// A clone copies every chunk the template uses, so the last chunk's spare
// slots are paid by every session: at 1<<10 the 1056 object template filled
// two chunks and every session allocated 180 KB of objects to hold 93 KB. At
// 1<<7 the slack is under 11 KB. Chunks are carved from batches (see
// addChunk) so a growing list makes no more Go allocations than whole 1<<10
// chunks did.
const chunkBits = 7

// chunkLen is the number of elements in one chunk.
const chunkLen = 1 << chunkBits

// chunkBatchMax is the most elements one batch of chunks holds: 8 chunks.
const chunkBatchMax = 8 * chunkLen

// chunkList is an append-only sequence stored in fixed capacity chunks.
//
// Growing it never copies an element, so a pointer from At stays valid until
// reset, and the memory held is the live elements plus at most one partly
// filled batch. A plain appended slice grows by about 1.25x once large, so it
// allocates about five times its final size and copies every element at each
// growth. Element i lives at chunks[i>>chunkBits][i&(chunkLen-1)]; every chunk
// has capacity chunkLen and length equal to its filled slots, so indexing past
// the end panics like a slice index and appending never reallocates a chunk.
// A list filled through AppendZero instead starts its first chunk small and
// grows it to chunkLen, so a short list stays short; see AppendZero.
type chunkList[T any] struct {
	chunks [][]T
	n      int
	// spare holds the zeroed chunks of the last batch not yet opened; its
	// length is a multiple of chunkLen.
	spare []T
	// batch is the element count of the next batch, 0 for chunkLen.
	batch int
}

// addChunk appends an empty chunk of capacity chunkLen, carved from the
// spare batch or a new one. Batches start at one chunk and double up to
// chunkBatchMax, so a short list holds one chunk and a long one makes one Go
// allocation per chunkBatchMax elements. It is kept out of line so Push and
// PushZero, which call it once per chunkLen elements, stay within the
// inliner's budget.
//
//go:noinline
func (c *chunkList[T]) addChunk() {
	// Allocate the next batch when the spare one is used up.
	if len(c.spare) == 0 {
		n := max(c.batch, chunkLen)
		c.spare = make([]T, n)
		c.batch = min(2*n, chunkBatchMax)
	}

	// Carve the first spare chunk.
	c.chunks = append(c.chunks, c.spare[:0:chunkLen])
	c.spare = c.spare[chunkLen:]
}

// Len returns the number of elements pushed.
func (c *chunkList[T]) Len() int { return c.n }

// Push appends x and returns its index.
func (c *chunkList[T]) Push(x T) int {
	// Open a new chunk when the last one is full.
	i := c.n
	if len(c.chunks) == i>>chunkBits {
		c.addChunk()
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
		c.addChunk()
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
		c.addChunk()
	}

	// Extend the last chunk by one slot.
	last := &c.chunks[len(c.chunks)-1]
	*last = (*last)[:len(*last)+1]
	c.n++
	return i, &(*last)[len(*last)-1]
}

// tryPushZero is PushZero when the last chunk has room, and otherwise
// reports false and changes nothing. It makes no call, so it inlines into
// Heap.New and Strings.push, which call PushZero only for the first element
// of each chunk.
func (c *chunkList[T]) tryPushZero() (int, *T, bool) {
	// Extend the last chunk by one slot.
	i := c.n
	if i&(chunkLen-1) == 0 {
		return 0, nil, false
	}
	last := &c.chunks[len(c.chunks)-1]
	*last = (*last)[:len(*last)+1]
	c.n++
	return i, &(*last)[len(*last)-1], true
}

// At returns a pointer to element i. It panics when i was never pushed.
func (c *chunkList[T]) At(i int) *T {
	return &c.chunks[i>>chunkBits][i&(chunkLen-1)]
}

// clone returns a list holding a copy of every element, so later appends to
// either list never touch the other. Its chunks are carved from one batch
// sized to the elements, so a clone makes one allocation and holds less than
// one chunk of spare slots; a first chunk AppendZero left short stays short.
func (c *chunkList[T]) clone() chunkList[T] {
	// A list whose only chunk is short copies into one of the same capacity.
	out := chunkList[T]{chunks: make([][]T, len(c.chunks)), n: c.n}
	if len(c.chunks) == 1 && cap(c.chunks[0]) < chunkLen {
		out.chunks[0] = append(make([]T, 0, cap(c.chunks[0])), c.chunks[0]...)
		return out
	}

	// Otherwise carve every chunk from one batch and copy into it.
	block := make([]T, len(c.chunks)*chunkLen)
	for i, ch := range c.chunks {
		out.chunks[i] = append(block[i*chunkLen:i*chunkLen:(i+1)*chunkLen], ch...)
	}
	return out
}

// truncate drops the elements from n on, freeing the chunks past them and
// zeroing the rest of the last one kept, as PushZero needs.
func (c *chunkList[T]) truncate(n int) {
	// Retain a zeroed first chunk on empty truncation so oscillating maps and
	// sets reuse their backing slice without reallocating.
	if n == 0 {
		if len(c.chunks) > 0 {
			clear(c.chunks[0])
			c.chunks[0] = c.chunks[0][:0]
			clear(c.chunks[1:])
			c.chunks = c.chunks[:1]
		}
		c.n = 0
		return
	}

	// Drop the whole chunks, then the end of the one that holds element n-1.
	keep := (n + chunkLen - 1) >> chunkBits
	clear(c.chunks[keep:])
	c.chunks = c.chunks[:keep]
	if tail := n & (chunkLen - 1); tail != 0 {
		last := &c.chunks[keep-1]
		clear((*last)[tail:])
		*last = (*last)[:tail]
	}
	c.n = n
}

// Reset drops every element.
func (c *chunkList[T]) Reset() { *c = chunkList[T]{} }
