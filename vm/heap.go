package vm

// heapChunkBits sizes a heap chunk: 1<<10 objects, about 232 KiB.
const heapChunkBits = 10

// heapChunkLen is the number of objects in one heap chunk.
const heapChunkLen = 1 << heapChunkBits

// Heap stores all allocated objects indexed by Id.
//
// Objects live in fixed-capacity chunks, so growing the heap never copies an
// object and a *Obj from Get stays valid for the heap's life. A single
// appended slice grew by about 1.25x once large, allocating about five times
// the live heap and copying every object at each growth.
type Heap struct {
	// chunks holds the objects; id i lives at chunks[i>>heapChunkBits][i&(heapChunkLen-1)].
	// Every chunk has capacity heapChunkLen and length equal to its filled
	// slots, so only the last chunk is short and appending never reallocates.
	chunks [][]Obj
	// n is the number of objects pushed.
	n int
	// Shape is the last shape number handed out, which only grows.
	Shape uint32
}

// Len returns the number of object slots in the heap.
func (h *Heap) Len() int { return h.n }

// Push appends obj to the heap and returns its Id.
func (h *Heap) Push(obj Obj) Id {
	// Open a new chunk when the last one is full.
	id := h.n
	if id&(heapChunkLen-1) == 0 {
		h.chunks = append(h.chunks, make([]Obj, 0, heapChunkLen))
	}
	c := &h.chunks[len(h.chunks)-1]
	*c = append(*c, obj)
	h.n++
	return Id(id)
}

// Get returns a pointer to the object at id, which stays valid as the heap
// grows. Like indexing a slice, it panics when id was never pushed: the
// chunk's length bounds the slot index.
func (h *Heap) Get(id Id) *Obj {
	return &h.chunks[id>>heapChunkBits][id&(heapChunkLen-1)]
}

// Reset replaces the heap's objects with objs, keeping Shape.
func (h *Heap) Reset(objs []Obj) {
	h.chunks, h.n = nil, 0
	for i := range objs {
		h.Push(objs[i])
	}
}
