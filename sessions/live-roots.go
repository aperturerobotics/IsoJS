package sessions

import (
	"math"
	"sync/atomic"

	"github.com/aperturerobotics/isojs/vm"
)

var nextSessionID atomic.Uint64

// rootSlot stores one pinned value and its generation counter.
type rootSlot struct {
	generation uint32
	occupied   bool
	val        vm.Value
}

// LiveRoots maintains the pinned root table for a LiveSession and feeds its
// live entries directly into vm.Vm.AddRoots.
type LiveRoots struct {
	// sessionID uniquely identifies this root table.
	sessionID uint64
	// pinned stores active and recycled slots.
	pinned []rootSlot
	// free lists reusable slot indices.
	free []uint32
}

// NewLiveRoots constructs an empty LiveRoots table.
func NewLiveRoots() *LiveRoots {
	return &LiveRoots{sessionID: nextSessionID.Add(1)}
}

// Visit reports every currently pinned value to the VM garbage collector.
func (lr *LiveRoots) Visit(visit func(vm.Value)) {
	if lr == nil {
		return
	}
	for _, s := range lr.pinned {
		if s.occupied {
			visit(s.val)
		}
	}
}

// Insert pins v and returns its ABA-safe Root handle.
func (lr *LiveRoots) Insert(v vm.Value) (Root, bool) {
	// Reject calls against a nil root table.
	if lr == nil {
		return Root{}, false
	}

	// Reuse a freed slot when available, preserving its bumped generation.
	if n := len(lr.free); n > 0 {
		slot := lr.free[n-1]
		lr.free = lr.free[:n-1]
		entry := &lr.pinned[slot]
		entry.occupied = true
		entry.val = v
		return Root{sessionID: lr.sessionID, slot: slot, generation: entry.generation}, true
	}

	// Append a new slot when within uint32 capacity.
	if len(lr.pinned) >= math.MaxUint32 {
		return Root{}, false
	}
	slot := uint32(len(lr.pinned))
	lr.pinned = append(lr.pinned, rootSlot{generation: 1, occupied: true, val: v})
	return Root{sessionID: lr.sessionID, slot: slot, generation: 1}, true
}

// Get resolves root to its pinned vm.Value, returning false when stale or
// owned by another session.
func (lr *LiveRoots) Get(root Root) (vm.Value, bool) {
	if lr == nil || root.sessionID != lr.sessionID || root.generation == 0 || int(root.slot) >= len(lr.pinned) {
		return vm.UndefValue(), false
	}
	entry := &lr.pinned[root.slot]
	if !entry.occupied || entry.generation != root.generation {
		return vm.UndefValue(), false
	}
	return entry.val, true
}

// Remove unpins root in O(1), advancing its generation to invalidate stale
// copies.
func (lr *LiveRoots) Remove(root Root) {
	// Validate ownership and generation before mutating the slot.
	if lr == nil || root.sessionID != lr.sessionID || root.generation == 0 || int(root.slot) >= len(lr.pinned) {
		return
	}
	entry := &lr.pinned[root.slot]
	if !entry.occupied || entry.generation != root.generation {
		return
	}

	// Clear the pinned value, advance generation, and recycle the slot.
	entry.occupied = false
	entry.val = vm.UndefValue()
	entry.generation++
	if entry.generation == 0 {
		entry.generation = 1
	}
	lr.free = append(lr.free, root.slot)
}

// Clear drops all pinned entries so the VM can reclaim them.
func (lr *LiveRoots) Clear() {
	if lr == nil {
		return
	}
	clear(lr.pinned)
	lr.pinned = nil
	lr.free = nil
}
