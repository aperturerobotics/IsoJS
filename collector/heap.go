package collector

import (
	"fmt"
	"iter"
	"unsafe"
)

// marks holds the heap's per-object GC coloring, grey worklist, partial-trace
// resume cursor, and non-object references queued by the write barrier.
type marks struct {
	color   []uint8
	grey    []Id
	resume  *resumeCursor
	pending []Ref
}

type resumeCursor struct {
	id   Id
	from int
}

// Weak tracks live WeakMap/WeakSet tables reached during a cycle and values
// waiting on currently-white keys (Hayes 1997 ephemeron algorithm).
type Weak struct {
	tables   []Id
	atTable  int
	atPos    uint64
	waiting  []uint32
	parked   []parkedValue
	released []uint32
}

type parkedValue struct {
	val  Value
	next uint32
}

func (w *Weak) release(id Id) {
	// Pop the waiting list head for this key and enqueue it for incremental marking.
	idx := int(id)
	if idx < len(w.waiting) && w.waiting[idx] != 0 {
		first := w.waiting[idx]
		w.waiting[idx] = 0
		w.released = append(w.released, first)
	}
}

func (w *Weak) done() bool {
	return len(w.released) == 0 && w.atTable >= len(w.tables)
}

// Heap stores all runtime objects in fixed-size chunks (HeapChunk = 1024)
// layered over an optional copy-on-write base image. Writes during marking
// trigger a Yuasa snapshot-at-the-beginning write barrier via GetMut.
type Heap struct {
	chunks      [][]Obj
	baseShared  []Obj // non-nil when sharing an immutable boot/base slice
	baseOwn     []Obj // non-nil once copied on first write or created from boot
	len         int
	Marking     bool
	WeakEnabled bool
	marks       marks
}

// WithCapacity allocates an empty Heap whose first chunk starts with capacity min(n, HeapChunk).
func WithCapacity(n int) *Heap {
	cap0 := min(max(n, 0), HeapChunk)
	return &Heap{
		chunks: [][]Obj{make([]Obj, 0, cap0)},
	}
}

func (h *Heap) baseSlice() []Obj {
	if h.baseShared != nil {
		return h.baseShared
	}
	return h.baseOwn
}

// CloneBase creates a fresh run's heap sharing h's first chunk as a copy-on-write base.
func (h *Heap) CloneBase() *Heap {
	if len(h.chunks) != 1 {
		panic(fmt.Sprintf("collector: eager builtins image heap must fit in a single chunk (got %d)", len(h.chunks)))
	}
	heap := WithCapacity(34)
	objs := h.chunks[0]
	heap.baseShared = objs
	heap.len = len(objs)
	return heap
}

// FlattenForBoot clones all objects in id order into a contiguous slice for boot caching.
func (h *Heap) FlattenForBoot() ([]Obj, error) {
	out := make([]Obj, 0, h.len)
	for o := range h.Iter() {
		cp, err := o.CloneBoot()
		if err != nil {
			return nil, err
		}
		out = append(out, cp)
	}
	return out, nil
}

// FromBoot initializes a fresh Heap from a cached boot object slice.
func FromBoot(objs []Obj, weak bool) (*Heap, error) {
	base := make([]Obj, 0, len(objs))
	for i := range objs {
		cp, err := objs[i].CloneBoot()
		if err != nil {
			return nil, err
		}
		base = append(base, cp)
	}
	heap := WithCapacity(34)
	heap.len = len(base)
	heap.baseOwn = base
	heap.WeakEnabled = weak
	return heap, nil
}

// ownBase materializes a mutable copy of baseShared on first write.
func (h *Heap) ownBase() []Obj {
	if h.baseShared != nil {
		cp := make([]Obj, len(h.baseShared))
		for i := range h.baseShared {
			cp[i] = h.baseShared[i].CloneBase()
		}
		h.baseOwn = cp
		h.baseShared = nil
	}
	return h.baseOwn
}

// BytesOf returns a pointer to the byte slice of a KindStorage object, bypassing
// the write barrier because raw bytes contain no GC references.
func (h *Heap) BytesOf(id Id) *[]byte {
	if int(id) >= h.len {
		return nil
	}
	o := h.slotMut(int(id))
	if o.Kind != KindStorage {
		return nil
	}
	return &o.Storage
}

// Len returns the total number of object slots in the heap.
func (h *Heap) Len() int {
	return h.len
}

// Iter yields pointers to all objects in the heap in ascending ID order.
func (h *Heap) Iter() iter.Seq[*Obj] {
	return func(yield func(*Obj) bool) {
		base := h.baseSlice()
		for i := range base {
			if !yield(&base[i]) {
				return
			}
		}
		for c := range h.chunks {
			chunk := h.chunks[c]
			for i := range chunk {
				if !yield(&chunk[i]) {
					return
				}
			}
		}
	}
}

// OwnedObjs yields pointers to objects owned by this heap (excluding shared base objects).
func (h *Heap) OwnedObjs() iter.Seq[*Obj] {
	return func(yield func(*Obj) bool) {
		if h.baseShared == nil {
			for i := range h.baseOwn {
				if !yield(&h.baseOwn[i]) {
					return
				}
			}
		}
		for c := range h.chunks {
			chunk := h.chunks[c]
			for i := range chunk {
				if !yield(&chunk[i]) {
					return
				}
			}
		}
	}
}

// ChunkSlabBytes returns the bytes reserved by owned chunk slabs and an owned base slab.
func (h *Heap) ChunkSlabBytes() int {
	bytes := sliceBytes(h.chunks)
	for _, chunk := range h.chunks {
		bytes += sliceBytes(chunk)
	}
	if h.baseShared == nil {
		bytes += sliceBytes(h.baseOwn)
	}
	return bytes
}

// MarksBytes returns the bytes reserved by the heap's GC mark slices.
func (h *Heap) MarksBytes() int {
	return sliceBytes(h.marks.color) + sliceBytes(h.marks.grey) + sliceBytes(h.marks.pending)
}

// ChunkCount returns the number of backing chunks currently allocated.
func (h *Heap) ChunkCount() int {
	return len(h.chunks)
}

func (h *Heap) slot(i int) *Obj {
	base := h.baseSlice()
	if i < len(base) {
		return &base[i]
	}
	idx := i - len(base)
	return &h.chunks[idx>>HeapChunkBits][idx&HeapChunkMask]
}

func (h *Heap) slotMut(i int) *Obj {
	baseLen := len(h.baseSlice())
	if i < baseLen {
		return &h.ownBase()[i]
	}
	idx := i - baseLen
	return &h.chunks[idx>>HeapChunkBits][idx&HeapChunkMask]
}

// Get returns a read-only pointer to object slot i.
func (h *Heap) Get(i int) *Obj {
	return h.slot(i)
}

// GetMut returns a mutable pointer to object slot i, running the Yuasa write
// barrier first when marking is active.
func (h *Heap) GetMut(i int) *Obj {
	if h.Marking {
		h.barrier(i)
	}
	return h.slotMut(i)
}

// Push appends a new object to the heap, growing the first chunk by doubling up
// to HeapChunk and allocating subsequent chunks at full HeapChunk capacity.
func (h *Heap) Push(o Obj) {
	if len(h.chunks) > 0 {
		last := &h.chunks[len(h.chunks)-1]
		if len(*last) < cap(*last) {
			*last = append(*last, o)
			h.len++
			return
		}
	}
	h.pushSlow(o)
	h.len++
}

func (h *Heap) pushSlow(o Obj) {
	// Grow chunk 0 in place up to HeapChunk; allocate full chunks thereafter.
	if len(h.chunks) > 0 {
		last := &h.chunks[len(h.chunks)-1]
		if cap(*last) < HeapChunk {
			more := min(max(cap(*last), 16), HeapChunk-cap(*last))
			grown := make([]Obj, len(*last), cap(*last)+more)
			copy(grown, *last)
			grown = append(grown, o)
			*last = grown
			return
		}
	}
	chunk := make([]Obj, 0, HeapChunk)
	chunk = append(chunk, o)
	h.chunks = append(h.chunks, chunk)
}

// Put overwrites freed slot i directly, bypassing the write barrier.
func (h *Heap) Put(i int, o Obj) {
	*h.slotMut(i) = o
}

// dropFreeTail drops free trailing slots from to (clamped to baseLen) to the end,
// removing at most one chunk per call. Returns the number of slots dropped.
func (h *Heap) dropFreeTail(to int) int {
	baseLen := len(h.baseSlice())
	if to < baseLen {
		to = baseLen
	}
	oldLen := h.len
	if to >= oldLen {
		return 0
	}
	start := baseLen + (len(h.chunks)-1)*HeapChunk
	if len(h.chunks) > 1 && start >= to {
		h.chunks[len(h.chunks)-1] = nil
		h.chunks = h.chunks[:len(h.chunks)-1]
		h.len = start
	} else {
		lastIdx := len(h.chunks) - 1
		chunk := h.chunks[lastIdx]
		clear(chunk[to-start:])
		h.chunks[lastIdx] = chunk[:to-start]
		h.len = to
	}
	if len(h.marks.color) > h.len {
		h.marks.color = h.marks.color[:h.len]
	}
	return oldLen - h.len
}

// MarkContainedID marks object id as referenced by a container without triggering
// the write barrier or cloning a shared base.
func (h *Heap) MarkContainedID(id Id) {
	baseLen := len(h.baseSlice())
	if int(id) >= baseLen {
		idx := int(id) - baseLen
		c := idx >> HeapChunkBits
		s := idx & HeapChunkMask
		if c < len(h.chunks) && s < len(h.chunks[c]) {
			h.chunks[c][s].Contained = true
		}
	}
}

// MarkContained marks v's object as contained if v is an object value.
func (h *Heap) MarkContained(v Value) {
	if v.Kind == ValueObj {
		h.MarkContainedID(Id(v.ID))
	}
}

// MarkContainedSlice marks every object value in vals as contained.
func (h *Heap) MarkContainedSlice(vals []Value) {
	baseLen := len(h.baseSlice())
	for _, v := range vals {
		if v.Kind == ValueObj && int(v.ID) >= baseLen {
			idx := int(v.ID) - baseLen
			c := idx >> HeapChunkBits
			s := idx & HeapChunkMask
			if c < len(h.chunks) && s < len(h.chunks[c]) {
				h.chunks[c][s].Contained = true
			}
		}
	}
}

// MarkAllContained marks every non-base object in the heap as contained.
func (h *Heap) MarkAllContained() {
	for c := range h.chunks {
		for i := range h.chunks[c] {
			h.chunks[c][i].Contained = true
		}
	}
}

// IsContained reports whether object id is marked contained (base objects are always contained).
func (h *Heap) IsContained(id Id) bool {
	baseLen := len(h.baseSlice())
	if int(id) < baseLen {
		return true
	}
	idx := int(id) - baseLen
	return h.chunks[idx>>HeapChunkBits][idx&HeapChunkMask].Contained
}

// barrier traces object i before its first mutation during marking so no
// reference present at the start of the cycle is lost.
func (h *Heap) barrier(i int) {
	m := &h.marks
	if i >= len(m.color) {
		return
	}
	c := m.color[i]
	if c != ColorWhite && c != ColorGrey {
		return
	}
	// In runs with weak tables, queue white objects so tracing can register tables or release waiting values.
	if h.WeakEnabled && c == ColorWhite {
		m.grey = append(m.grey, Id(i))
	}
	m.color[i] = ColorBlack

	// Shade object children immediately; defer non-object refs to pending for the next step.
	o := h.slot(i)
	o.Children(func(r Ref) {
		if r.Kind == RefObj {
			idx := int(r.ID)
			if idx < len(m.color) && m.color[idx] == ColorWhite {
				m.color[idx] = ColorGrey
				m.grey = append(m.grey, Id(r.ID))
			}
			return
		}
		m.pending = append(m.pending, r)
	})
}

// sweepWeak deletes entries with non-black keys from live WeakMaps and WeakSets
// in bounded chunks until budget is exhausted. Returns true when all tables are swept.
func (h *Heap) sweepWeak(weak *Weak, budget int) bool {
	chunkSize := Chunk
	if Stress() {
		chunkSize = StressChunk
	}
	color := h.marks.color
	at := weak.atTable
	pos := weak.atPos
	work := 0

	// Sweep each reached weak table incrementally by logical entry position.
	for at < len(weak.tables) && work < budget {
		id := weak.tables[at]
		n := 0
		if int(id) < len(color) && color[id] == ColorBlack {
			o := h.slotMut(int(id))
			if (o.Kind == KindWeakMap || o.Kind == KindWeakSet) && o.Weak != nil {
				liveBefore := o.Weak.Live
				n = o.Weak.SweepWeak(&pos, min(chunkSize, budget-work), func(k Id) bool {
					return int(k) < len(color) && color[k] == ColorBlack
				})
				work += (liveBefore - o.Weak.Live) * WeakDelete
				if n == 0 {
					work += o.Weak.CompactWithin(chunkSize)
				}
			}
		}
		work += max(n, 1)
		if n == 0 {
			at++
			pos = 0
		}
	}

	weak.atTable = at
	weak.atPos = pos
	return at >= len(weak.tables)
}

func sliceBytes[T any](s []T) int {
	var zero T
	return cap(s) * int(unsafe.Sizeof(zero))
}
