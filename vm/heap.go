package vm

// Heap stores all allocated objects indexed by Id.
//
// Objects live in a chunkList, so growing the heap never copies an object and
// a *Obj from Get stays valid for the heap's life.
type Heap struct {
	// objs holds the objects; object id is element id.
	objs chunkList[Obj]
	// Shape is the last shape number handed out, which only grows.
	Shape uint32
}

// Len returns the number of object slots in the heap.
func (h *Heap) Len() int { return h.objs.Len() }

// Push appends obj to the heap and returns its Id.
func (h *Heap) Push(obj Obj) Id { return Id(h.objs.Push(obj)) }

// Get returns a pointer to the object at id, which stays valid as the heap
// grows. Like indexing a slice, it panics when id was never pushed.
func (h *Heap) Get(id Id) *Obj { return h.objs.At(int(id)) }

// Reset replaces the heap's objects with objs, keeping Shape.
func (h *Heap) Reset(objs []Obj) {
	h.objs.Reset()
	for i := range objs {
		h.objs.Push(objs[i])
	}
}
