package vm

import "testing"

// TestChunkListBatches checks that a growing list makes one Go allocation per
// batch rather than per chunk, keeps pointers stable while it grows, and that
// a clone copies every element into chunks the original no longer shares.
func TestChunkListBatches(t *testing.T) {
	// Push enough for several full batches and keep a pointer to the first.
	n := 3*chunkBatchMax + 5
	var c chunkList[int]
	allocs := testing.AllocsPerRun(1, func() {
		c.Reset()
		for i := range n {
			c.Push(i)
		}
	})
	first := c.At(0)
	for i := range n {
		c.Push(i)
	}
	if c.At(0) != first {
		t.Fatal("growing the list moved element 0")
	}

	// Batches of 1, 2, 4 then 8 chunks, plus the growth of the chunk index:
	// far fewer allocations than one per chunk.
	if chunks := n / chunkLen; allocs >= float64(chunks) {
		t.Fatalf("%v allocations for %d chunks, want fewer than one per chunk", allocs, chunks)
	}

	// A clone holds the same elements in its own chunks.
	cl := c.clone()
	if cl.Len() != c.Len() {
		t.Fatalf("clone has %d elements, want %d", cl.Len(), c.Len())
	}
	*cl.At(7) = -1
	cl.Push(-2)
	if *c.At(7) != 7 {
		t.Fatal("writing the clone changed the original")
	}
	for i := range c.Len() {
		if i != 7 && *cl.At(i) != *c.At(i) {
			t.Fatalf("clone element %d is %d, want %d", i, *cl.At(i), *c.At(i))
		}
	}
	if got := *cl.At(c.Len()); got != -2 {
		t.Fatalf("pushed clone element is %d, want -2", got)
	}

	// tryPushZero fills a chunk's room and refuses the first slot of the
	// next, which PushZero then opens, as Heap.New uses them.
	var z chunkList[int]
	for i := range 2*chunkLen + 3 {
		j, p, ok := z.tryPushZero()
		if ok != (i%chunkLen != 0) {
			t.Fatalf("tryPushZero at %d reported %v", i, ok)
		}
		if !ok {
			j, p = z.PushZero()
		}
		if j != i || p != z.At(i) || *p != 0 {
			t.Fatalf("push %d gave index %d", i, j)
		}
		*p = i
	}
}
