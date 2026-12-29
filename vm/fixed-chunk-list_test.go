package vm

import "testing"

// TestFixedChunkListBatches checks that a growing fixedChunkList batches chunk
// allocations, keeps pointers stable while growing, clones independently, and
// supports tryPushZero across chunk boundaries.
func TestFixedChunkListBatches(t *testing.T) {
	// Push enough elements for several full batches and keep a pointer to element 0.
	n := 3*chunkBatchMax + 5
	var c fixedChunkList[int]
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
		t.Fatal("growing fixedChunkList moved element 0")
	}

	// Batches amortize allocations well below one allocation per chunk.
	if chunks := n / chunkLen; allocs >= float64(chunks) {
		t.Fatalf("%v allocations for %d chunks, want fewer than one per chunk", allocs, chunks)
	}

	// A clone holds the same elements in independent chunks.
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

	// tryPushZero fills a chunk and refuses the first slot of each new chunk.
	var z fixedChunkList[int]
	for i := range 2*chunkLen + 3 {
		j, p, ok := z.tryPushZero()
		if ok != (i%chunkLen != 0) {
			t.Fatalf("tryPushZero at %d reported %v", i, ok)
		}
		if !ok {
			j, p = z.PushZero()
		}
		if j != i || *p != 0 {
			t.Fatalf("slot %d: got index %d, value %d", i, j, *p)
		}
		*p = i + 1
	}
	for i := range 2*chunkLen + 3 {
		if got := *z.At(i); got != i+1 {
			t.Fatalf("At(%d) = %d, want %d", i, got, i+1)
		}
	}
}
