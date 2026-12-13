package ops

import (
	"math/big"
)

// Heap stores every object; slot 0 is reserved for [NoID].
type Heap struct {
	// Objs holds the objects, indexed by id; slot 0 stays nil.
	Objs []*Obj
	// BigInts holds the value of each BigInt, keyed by its object id.
	BigInts map[ID]*big.Int
	// Bytes is the approximate number of bytes the heap holds.
	Bytes uint64

	bigByText map[string]ID
}

// NewHeap returns an empty heap.
func NewHeap() *Heap {
	return &Heap{
		Objs:      []*Obj{nil},
		BigInts:   make(map[ID]*big.Int),
		bigByText: make(map[string]ID),
	}
}

// Alloc stores o and returns its id.
func (h *Heap) Alloc(o *Obj) ID {
	h.Objs = append(h.Objs, o)
	h.Bytes += objBytes + uint64(len(o.Items))*ElementBytes
	return ID(len(h.Objs) - 1)
}

// Get returns the object id.
func (h *Heap) Get(id ID) *Obj { return h.Objs[id] }

// Len returns the number of slots, including the reserved one.
func (h *Heap) Len() int { return len(h.Objs) }

// MarkContained records that v, if an object, is now stored in another object.
func (h *Heap) MarkContained(v Value) {
	if v.Tag == TagObj {
		h.Objs[v.ID].Flags |= ObjContained
	}
}

// IsContained reports whether id has been stored in another object.
func (h *Heap) IsContained(id ID) bool { return h.Objs[id].Flags&ObjContained != 0 }
