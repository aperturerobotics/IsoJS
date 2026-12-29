package vm

import (
	"slices"
	"sync/atomic"
)

// Heap stores all allocated objects indexed by Id.
//
// Objects live in a chunkList, so growing the heap never copies an object and
// a *Obj from Get stays valid for the heap's life.
type Heap struct {
	// objs holds the objects; object id is element id.
	objs fixedChunkList[Obj]
	// Shape is the last unique shape number handed out. Unique shapes run
	// from uniqueShapes up and wrap back to it.
	Shape uint32
	// shapes is the transition tree of shared shapes; see addShape.
	shapes []shapeNode
	// propSlab is the block literalProps carves property lists from.
	propSlab slab[Prop]
	// itemSlab is the block literalItems carves array element lists from.
	itemSlab slab[Value]
	// nativeSlab is the block newNative carves native function payloads from.
	nativeSlab slab[NativeData]
	// promiseSlab is the block newPromiseData carves promise states from.
	promiseSlab slab[PromiseData]
	// reactionSlab is the block a pending promise's first reaction is
	// carved from; see addReaction.
	reactionSlab slab[Reaction]
	// failureSlab is the block newFailure carves error failure records from.
	failureSlab slab[Failure]
	// closureSlab and upvalSlab are the blocks makeClosure carves closure
	// payloads and their captured cell lists from.
	closureSlab slab[ClosureData]
	upvalSlab   slab[uint32]
	// mapIterSlab is the block newMapIter carves iterator states from.
	mapIterSlab slab[MapIterData]
	// bytesSlab is the block NewBytesObj carves byte view payloads from.
	bytesSlab slab[BytesView]
	// storageSlab is the block NewStorage carves byte storage boxes from.
	storageSlab slab[storageBox]
	// decoderSlab is the block NewDecoder carves text decoder states from.
	decoderSlab slab[DecoderData]
	// byteSlab is the block allocBytes carves short byte buffers from.
	byteSlab slab[byte]
	// genSlab is the block newGenState carves generator states from.
	genSlab slab[GenState]
	// asyncGenSlab is the block newAsyncGenState carves async generator states from.
	asyncGenSlab slab[AsyncGenState]
	// settledSlab is the block allocSettled carves promise resolver flags from.
	settledSlab slab[bool]
	// combSlab is the block newCombState carves promise combinator states from.
	combSlab slab[CombState]
	// accs holds the accessor halves properties refer to by index. Its
	// entries are never written, so a clone shares them; between
	// collections it only grows, and compactAccessors replaces it with the
	// entries the heap's properties still name.
	accs []accessor
	// accsKept is how many entries the last compaction kept, which sets
	// when the next one runs.
	accsKept int
	// free holds the slots the last collection's sweep found unreached,
	// cleared, lowest id last so New reuses low slots first. Only a sweep
	// adds to it, and each sweep rebuilds it whole.
	free []Id
	// clockBase is the sweeps' total growth of free, so clock counts every
	// object New has handed out.
	clockBase uint64
	// sharedNatives has a bit set for each object whose native payload this
	// heap shares with the template it was cloned from, and so with every
	// other clone of it. Heap.clone sets them; OwnNative copies the payload
	// before a write and clears the bit.
	sharedNatives []uint64
	// cloned is nonzero once Vm.Clone has copied this heap. Every payload it
	// held then is shared with the clone, so from then on OwnNative copies
	// before any write. Clone sets it atomically, since clones of one
	// template may run at once; nothing else writes it.
	cloned uint32
	// tag names this heap's shape tree in literal cache entries; zero until
	// the first entry is filled. See literalTag.
	tag uint32
	// matchShape caches the shared shape for RegExp match arrays (index, input, groups).
	matchShape uint32
}

// heapTags hands out literal cache tags. Tags start at 1<<31, above every
// object id (MaxObjects), so a literal entry's Holder never equals a
// prototype entry's.
var heapTags atomic.Uint32

// literalTag returns the tag a literal cache entry filled against this
// heap's shape tree carries. The tree only grows, so a shape number keeps
// its key sequence for the heap's life; a clone copies the tree and then
// grows it apart, so it starts untagged and draws its own tag.
func (h *Heap) literalTag() uint32 {
	if h.tag == 0 {
		h.tag = heapTags.Add(1) | 1<<31
	}
	return h.tag
}

// clock returns the objects New has handed out, the collector's
// allocation clock. Between sweeps each New either pushes a slot or pops
// a free one, raising Live by one, and the sweep moves clockBase by as
// much as it grows free, so New pays no counter of its own.
func (h *Heap) clock() uint64 { return h.clockBase + uint64(h.Live()) }

// slab is a block that short lists are carved from in order, and the
// position of its unused rest. Keeping the position as an integer, rather
// than reslicing the block past each carve, means carving stores no pointer
// into the heap until a new block is needed, and so pays no garbage
// collector write barrier.
type slab[T any] struct {
	block []T
	next  int
}

// carve returns an empty list with room for n entries from the block,
// opening a new block of up to propSlabLen entries when the rest is short.
// n must be at most propSlabLen. The list's capacity ends at n, so an append
// past it reallocates rather than writing into the next list.
func (s *slab[T]) carve(n int) []T { return s.carveFrom(n, propSlabLen) }

// carveFrom is carve with blocks of at most size entries; n must be at most
// size. The first block holds slabMin entries and each later one twice the
// last, up to size, so a heap that carves a few lists, such as a fresh
// session's one promise, pays for a few entries rather than a whole block,
// while a long run still opens a full block per size carves.
func (s *slab[T]) carveFrom(n, size int) []T {
	if len(s.block)-s.next < n {
		s.block, s.next = make([]T, min(size, max(n, slabMin, 2*len(s.block)))), 0
	}
	at := s.next
	s.next += n
	return s.block[at : at : at+n]
}

// slabMin is the size of a slab's first block.
const slabMin = 16

// propSlabLen is how many entries one literalProps or literalItems block
// holds once its slab has grown.
const propSlabLen = 256

// New appends an object of kind inheriting from proto and returns its Id and
// a pointer to it, filled in place.
func (h *Heap) New(proto Id, kind ObjKind) (Id, *Obj) {
	// Reuse a swept slot, which the sweep left zero but for its prototype
	// and the capacity of a small property list, or append a zero one.
	if n := len(h.free); n > 0 {
		id := h.free[n-1]
		h.free = h.free[:n-1]
		obj := h.objs.At(int(id))
		obj.Proto, obj.Kind = proto, kind
		return id, obj
	}
	i, obj, ok := h.objs.tryPushZero()
	if !ok {
		i, obj = h.objs.PushZero()
	}
	obj.Proto, obj.Kind = proto, kind
	return Id(i), obj
}

// Live returns how many object slots are in use: every slot but the free
// ones.
func (h *Heap) Live() int { return h.objs.Len() - len(h.free) }

// literalProps returns an empty property list with room for n properties,
// carved from a shared block so an object literal costs no allocation of
// its own. The list's capacity ends at n, so an append past it reallocates
// rather than writing into the next list. A block stays reachable while any
// list carved from it does; the heap frees no object before it is dropped,
// so this pins no memory the program could get back.
func (h *Heap) literalProps(n int) []Prop {
	// A large literal gets its own list; a small one opens a new block when
	// the current one is short.
	if n > propSlabLen/4 {
		return make([]Prop, 0, n)
	}
	return h.propSlab.carve(n)
}

// literalItems returns an empty element list with room for n elements,
// carved from a shared block as literalProps carves property lists, with the
// same capacity cap and the same reasoning about pinned memory.
func (h *Heap) literalItems(n int) []Value {
	// A large array gets its own list; a small one opens a new block when
	// the current one is short.
	if n > propSlabLen/4 {
		return make([]Value, 0, n)
	}
	return h.itemSlab.carve(n)
}

// newClosureData returns a zeroed ClosureData carved from a shared block,
// as newNative carves native payloads; a block lives while any closure
// carved from it does.
func (h *Heap) newClosureData() *ClosureData {
	return &h.closureSlab.carve(1)[:1][0]
}

// upvalSlabLen is how many uint32 capture slots one upvalSlab block holds
// once grown (4 KiB), cutting allocation frequency in closure-heavy loops.
const upvalSlabLen = 1024

// newUpvals returns a list of n captured cell indexes, carved from a shared
// block when it is small; the caller fills every entry.
func (h *Heap) newUpvals(n int) []uint32 {
	// A long capture list gets its own; a short one shares a block.
	if n > propSlabLen/4 {
		return make([]uint32, n)
	}
	return h.upvalSlab.carveFrom(n, upvalSlabLen)[:n]
}

// newCombState carves a zeroed CombState from the shared combinator slab.
func (h *Heap) newCombState() *CombState {
	return &h.combSlab.carve(1)[:1][0]
}

// growProps returns list with room for n more properties and at least
// twice its capacity, carved from the shared literal block while it stays
// small, so an object built up one key at a time makes no Go allocation for
// its list. A larger list grows as slices.Grow grows it.
func (h *Heap) growProps(list []Prop, n int) []Prop {
	// A list past the carve limit grows on its own.
	need := max(len(list)+n, 2*cap(list), 4)
	if need > propSlabLen/4 {
		return slices.Grow(list, need-len(list))
	}
	return append(h.propSlab.carve(need), list...)
}

// ownProps ensures obj owns private mutable copies of its property list and
// key index, detaching from a cloned template (or isolating a template mutated
// after Clone) on first write.
func (h *Heap) ownProps(obj *Obj) {
	if obj.Props.shared {
		obj.Props.unshare()
		return
	}
	if atomic.LoadUint32(&h.cloned) != 0 && (len(obj.Props.List) > 0 || obj.Props.index != nil) {
		obj.Props.shared = true
		obj.Props.unshare()
	}
}

// pushProp is PropTable.PushNew with the list grown through growProps.
func (h *Heap) pushProp(pt *PropTable, key Atom, val Value, flags PropFlags) {
	if pt.shared {
		pt.unshare()
	} else if atomic.LoadUint32(&h.cloned) != 0 && (len(pt.List) > 0 || pt.index != nil) {
		pt.shared = true
		pt.unshare()
	}
	if len(pt.List) == cap(pt.List) {
		pt.List = h.growProps(pt.List, 1)
	}
	pt.PushNew(key, val, flags)
}

// newNative returns a zeroed NativeData carved from a shared block, so the
// thousand built-in functions a session installs share a few allocations.
// The pinned memory reasoning of literalProps applies: a block lives while
// any function carved from it does.
func (h *Heap) newNative() *NativeData {
	return &h.nativeSlab.carve(1)[:1][0]
}

// allocSettled returns a zeroed bool carved from a pointer-free slab for a
// promise resolver pair's shared settled flag.
func (h *Heap) allocSettled() *bool {
	return &h.settledSlab.carve(1)[:1][0]
}

// OwnNative returns the native payload of object id for writing, or nil
// when it has none. A payload another VM may read, one this clone shares
// with its template (sharedNatives) or any payload of a heap that has been
// cloned, is first replaced by a private copy, so the write reaches no other
// VM. Every write to a NativeData goes through here, and a writer takes the
// pointer, writes and lets it go, holding it across no Clone.
//
// A clone copies each shared payload once, on its first write; the writers
// are rare (console and module rebinding, a lazy Array.fromAsync), so a
// session pays about two dozen carved slots. A heap that has been cloned,
// such as the engine's template, copies on every write, since it has no
// record of which payloads its clones hold; nothing writes one in practice.
func (h *Heap) OwnNative(id Id) *NativeData {
	// Copy a payload another VM may read, and stop sharing it.
	o := h.Get(id)
	nd := o.Native()
	if nd == nil {
		return nil
	}
	w, bit := int(id)/64, uint64(1)<<(id%64)
	shared := w < len(h.sharedNatives) && h.sharedNatives[w]&bit != 0
	if shared || atomic.LoadUint32(&h.cloned) != 0 {
		own := h.newNative()
		*own = *nd
		o.Payload, nd = own, own
		if shared {
			h.sharedNatives[w] &^= bit
		}
	}
	return nd
}

// newPromiseData returns a pending PromiseData carved from a shared block,
// so a loop of awaits shares one allocation per block instead of making one
// per promise. The pinned memory reasoning of literalProps applies.
func (h *Heap) newPromiseData() *PromiseData {
	pd := &h.promiseSlab.carve(1)[:1][0]
	pd.Status = PromisePending
	return pd
}

// newFailure returns a failure record of kind with message msg, carved from
// a shared block so a loop that throws shares one allocation per block. The
// record is never written after it is set on an error, and the pinned memory
// reasoning of literalProps applies.
func (h *Heap) newFailure(kind DiagnosticKind, msg string) *Failure {
	f := &h.failureSlab.carve(1)[:1][0]
	f.Kind, f.Message = kind, msg
	return f
}

// Shape numbers below uniqueShapes are shared: each indexes its node in
// Heap.shapes, and node 0, shape zero, is the empty key sequence. Numbers
// from uniqueShapes up are unique to one object.
const uniqueShapes uint32 = 1 << 31

// Shared shape limits: an object past maxSharedKeys keys, and every
// transition once the tree holds maxShapeNodes nodes, takes a unique shape
// instead, so dictionary-like objects cannot grow the tree without bound.
const (
	maxSharedKeys = 64
	maxShapeNodes = 1 << 16
)

// shapeNode is one shared shape: its parent's key sequence plus one key.
// Most nodes have one transition out, kept inline. Further ones go in edges,
// scanned linearly, and past maxShapeEdges into more; node 0, where every
// literal starts, typically has several.
type shapeNode struct {
	// keys is the length of the node's key sequence.
	keys int32
	// nextKey and next are the first transition out, next zero when none.
	nextKey Atom
	next    uint32
	// edges holds the next transitions out in the order they were made.
	edges []shapeEdge
	// more holds transitions past maxShapeEdges by key.
	more map[Atom]uint32
}

// shapeEdge is one transition out of a shapeNode.
type shapeEdge struct {
	key  Atom
	next uint32
}

// maxShapeEdges bounds the linear scan of shapeNode.edges.
const maxShapeEdges = 8

// uniqueShape returns a shape number no other object holds.
func (h *Heap) uniqueShape() uint32 {
	h.Shape++
	if h.Shape < uniqueShapes {
		h.Shape = uniqueShapes
	}
	return h.Shape
}

// addShape returns the shape for a table that held n keys under shape from
// and has just appended key. An ordinary object that grew from empty one key
// at a time shares the shape of every other such object with the same keys
// in the same order. Any other table gets a unique shape.
//
// Vm.setProp first tries the node's inline transition itself, since a call
// here cannot inline: a unique shape fails its bounds check and a table whose
// shape was cleared after it grew fails the key count, so neither can follow
// a node it does not match. A node with no transition yet matches only key
// zero and yields shape zero, which names nothing and so is always safe.
func (h *Heap) addShape(from uint32, n int, key Atom) uint32 {
	// Start the tree at its empty node, then require the table to match from.
	if len(h.shapes) == 0 {
		h.shapes = append(h.shapes, shapeNode{})
	}
	if int(from) >= len(h.shapes) || int(h.shapes[from].keys) != n {
		return h.uniqueShape()
	}

	// Follow an existing transition.
	node := &h.shapes[from]
	if node.next != 0 && node.nextKey == key {
		return node.next
	}
	for _, e := range node.edges {
		if e.key == key {
			return e.next
		}
	}
	if next, ok := node.more[key]; ok {
		return next
	}

	// Add a transition while the tree has room.
	if n+1 > maxSharedKeys || len(h.shapes) >= maxShapeNodes {
		return h.uniqueShape()
	}
	next := uint32(len(h.shapes))
	switch {
	case node.next == 0:
		node.nextKey, node.next = key, next
	case len(node.edges) < maxShapeEdges:
		node.edges = append(node.edges, shapeEdge{key: key, next: next})
	default:
		if node.more == nil {
			node.more = make(map[Atom]uint32)
		}
		node.more[key] = next
	}
	h.shapes = append(h.shapes, shapeNode{keys: int32(n + 1)})
	return next
}

// Len returns the number of object slots in the heap.
func (h *Heap) Len() int { return h.objs.Len() }

// Get returns a pointer to the object at id, which stays valid as the heap
// grows. Like indexing a slice, it panics when id was never pushed.
func (h *Heap) Get(id Id) *Obj { return h.objs.At(int(id)) }

// Reset replaces the heap's objects with objs, keeping Shape.
func (h *Heap) Reset(objs []Obj) {
	// Drop existing objects, free slots, and slabs, then reload objs.
	h.objs.Reset()
	h.free = nil
	h.propSlab, h.itemSlab = slab[Prop]{}, slab[Value]{}
	h.bytesSlab, h.storageSlab, h.decoderSlab = slab[BytesView]{}, slab[storageBox]{}, slab[DecoderData]{}
	h.byteSlab, h.genSlab, h.asyncGenSlab = slab[byte]{}, slab[GenState]{}, slab[AsyncGenState]{}
	for i := range objs {
		h.objs.Push(objs[i])
	}
}

const (
	// byteSlabMax is the largest byte slice carved from Heap.byteSlab.
	byteSlabMax = 512
	// byteSlabLen is the size of a full byteSlab block.
	byteSlabLen = 8192
)

// allocBytes returns a zeroed byte slice of length and capacity n, carved from
// byteSlab when n <= byteSlabMax so short byte arrays amortize Go allocations.
func (h *Heap) allocBytes(n int) []byte {
	if n == 0 {
		return nil
	}
	if n > byteSlabMax {
		return make([]byte, n)
	}
	return h.byteSlab.carveFrom(n, byteSlabLen)[:n:n]
}

// newGenState carves a zeroed GenState from genSlab.
func (h *Heap) newGenState() *GenState {
	return &h.genSlab.carve(1)[:1][0]
}

// newAsyncGenState carves a zeroed AsyncGenState from asyncGenSlab with its
// single-request inline queue ready for use.
func (h *Heap) newAsyncGenState() *AsyncGenState {
	ag := &h.asyncGenSlab.carve(1)[:1][0]
	ag.Queue = ag.inlineQueue[:0]
	return ag
}
