package core

// Heap stores all allocated runtime objects.
type Heap struct {
	objs []Obj
}

// NewHeap creates a heap with the given initial capacity.
func NewHeap(capacity int) Heap {
	return Heap{objs: make([]Obj, 0, capacity)}
}

// Len returns the number of allocated objects.
func (h *Heap) Len() int { return len(h.objs) }

// Alloc stores an object on the heap and returns its ID.
func (h *Heap) Alloc(o Obj) ID {
	id := ID(len(h.objs))
	h.objs = append(h.objs, o)
	return id
}

// Get returns a pointer to the heap object with the given ID.
func (h *Heap) Get(id ID) *Obj {
	return &h.objs[id]
}

// MarkContained notifies the collector that v is referenced by a heap object.
func (h *Heap) MarkContained(_ Value) {}

// Clone returns a deep copy of the heap.
func (h *Heap) Clone() Heap {
	objs := make([]Obj, len(h.objs))
	for i := range h.objs {
		objs[i] = h.objs[i].Clone()
	}
	return Heap{objs: objs}
}
