package sessions

import (
	"math"
	"unsafe"
)

// LiveRoots holds the pinned root table and recycled host function indices for a LiveSession.
type LiveRoots struct {
	liveID uint64
	pinned []rootSlot
	free   []uint32
	fnFree []int
}

// NewLiveRoots allocates a LiveRoots table and registers its backing liveStore.
func NewLiveRoots() *LiveRoots {
	id := nextLiveID()
	registerLiveStore(id)
	return &LiveRoots{liveID: id}
}

// Values returns all currently pinned Values for GC root marking.
func (lr *LiveRoots) Values() []Value {
	live := len(lr.pinned) - len(lr.free)
	if live <= 0 {
		return nil
	}
	out := make([]Value, 0, live)
	for _, s := range lr.pinned {
		if s.occupied {
			out = append(out, s.val)
		}
	}
	return out
}

// Insert pins v and returns its ABA-safe Root handle.
func (lr *LiveRoots) Insert(v Value) (Root, bool) {
	// Reuse a freed slot if available, preserving its incremented generation.
	if n := len(lr.free); n > 0 {
		slot := lr.free[n-1]
		lr.free = lr.free[:n-1]
		entry := &lr.pinned[slot]
		entry.occupied = true
		entry.val = v
		return Root{liveID: lr.liveID, slot: slot, generation: entry.generation}, true
	}
	if len(lr.pinned) >= math.MaxUint32 {
		return Root{}, false
	}
	slot := uint32(len(lr.pinned))
	lr.pinned = append(lr.pinned, rootSlot{generation: 1, occupied: true, val: v})
	return Root{liveID: lr.liveID, slot: slot, generation: 1}, true
}

// Get resolves root to its pinned Value, returning false if stale or from another session.
func (lr *LiveRoots) Get(root Root) (Value, bool) {
	if root.liveID != lr.liveID || root.generation == 0 || int(root.slot) >= len(lr.pinned) {
		return ValueUndef(), false
	}
	entry := &lr.pinned[root.slot]
	if !entry.occupied || entry.generation != root.generation {
		return ValueUndef(), false
	}
	return entry.val, true
}

// Remove unpins root in O(1), advancing its slot generation to invalidate stale copies.
func (lr *LiveRoots) Remove(root Root) {
	if root.liveID != lr.liveID || root.generation == 0 || int(root.slot) >= len(lr.pinned) {
		return
	}
	entry := &lr.pinned[root.slot]
	if entry.occupied && entry.generation == root.generation {
		entry.occupied = false
		entry.val = ValueUndef()
		entry.generation = nextGen(entry.generation)
		lr.free = append(lr.free, root.slot)
	}
}

// TableBytes returns approximate bytes used by the root and free-list tables.
func (lr *LiveRoots) TableBytes() int {
	return int(unsafe.Sizeof(*lr)) +
		cap(lr.pinned)*int(unsafe.Sizeof(rootSlot{})) +
		cap(lr.free)*int(unsafe.Sizeof(uint32(0))) +
		cap(lr.fnFree)*int(unsafe.Sizeof(int(0)))
}
