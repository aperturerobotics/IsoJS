package snapshot

// Heap manages VM objects and slab chunks.
type Heap struct {
	// Objs holds the heap objects by id.
	Objs []Obj
	// ChunkSize is the slab size used when growing Objs.
	ChunkSize int
	// Weak reports that weak references are tracked.
	Weak bool
	// Marks is the mark bitmap of the collector.
	Marks []uint64
}

// NewHeap constructs a Heap with default chunk sizing.
func NewHeap() Heap {
	return Heap{
		Objs:      make([]Obj, 0, DefaultHeapChunkSize),
		ChunkSize: DefaultHeapChunkSize,
	}
}

// Len returns the number of allocated objects in the heap.
func (h *Heap) Len() int { return len(h.Objs) }

// Alloc appends an object to the heap and returns its ID.
func (h *Heap) Alloc(o Obj) ID {
	id := ID(len(h.Objs))
	if o.Kind == KindWeakMap || o.Kind == KindWeakSet {
		h.Weak = true
	}
	h.Objs = append(h.Objs, o)
	return id
}

// FlattenForBoot returns a dense copy of heap objects suitable for caching in a BootImage.
func (h *Heap) FlattenForBoot() ([]Obj, error) {
	out := make([]Obj, len(h.Objs))
	for i, o := range h.Objs {
		out[i] = o.Clone()
	}
	return out, nil
}

// ShrinkToFit releases excess capacity after garbage collection.
func (h *Heap) ShrinkToFit() {
	if cap(h.Objs) > len(h.Objs) {
		trimmed := make([]Obj, len(h.Objs))
		copy(trimmed, h.Objs)
		h.Objs = trimmed
	}
	h.Marks = nil
}
