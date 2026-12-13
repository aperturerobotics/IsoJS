package vm

// Heap stores all allocated objects indexed by Id.
type Heap struct {
	// Objs is the objects, indexed by id.
	Objs []Obj
	// Shape is the last shape number handed out, which only grows.
	Shape uint32
}

// Len returns the number of object slots in the heap.
func (h *Heap) Len() int { return len(h.Objs) }

// Push appends obj to the heap and returns its Id.
func (h *Heap) Push(obj Obj) Id {
	id := Id(len(h.Objs))
	h.Objs = append(h.Objs, obj)
	return id
}

// Get returns a pointer to the object at id.
func (h *Heap) Get(id Id) *Obj {
	return &h.Objs[id]
}
