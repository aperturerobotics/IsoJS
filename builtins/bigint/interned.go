package bigint

import (
	"github.com/aperturerobotics/isojs/vm"
)

// Interned deduplicates live heap BigInt objects by value hash.
type Interned struct {
	byHash   map[uint64]vm.Id
	collided []collidedEntry
}

// NewInterned constructs an empty BigInt interner.
func NewInterned() *Interned {
	return &Interned{byHash: make(map[uint64]vm.Id, 16)}
}

// HeapBytes returns an estimated byte footprint of the interner tables.
func (in *Interned) HeapBytes() int {
	return len(in.byHash)*24 + cap(in.collided)*16
}

// Add inserts id under hash h into the interner.
func (in *Interned) Add(h uint64, id vm.Id) {
	// Store the first entry in byHash and overflow hash collisions to collided.
	if in.byHash == nil {
		in.byHash = make(map[uint64]vm.Id, 16)
	}
	if _, exists := in.byHash[h]; exists {
		in.collided = append(in.collided, collidedEntry{hash: h, id: id})
		return
	}
	in.byHash[h] = id
}

// PruneDead drops every interned BigInt the collector's mark did not
// reach, then promotes a surviving collision into each hash left empty,
// so the table holds its entries weakly (vm.WeakInterner).
func (in *Interned) PruneDead(live func(vm.Id) bool) {
	// Drop dead primary entries and dead collisions.
	for h, id := range in.byHash {
		if !live(id) {
			delete(in.byHash, h)
		}
	}
	kept := in.collided[:0]
	for _, c := range in.collided {
		if live(c.id) {
			kept = append(kept, c)
		}
	}
	clear(in.collided[len(kept):])
	in.collided = kept

	// Move a collision into each primary slot that is now free.
	kept = in.collided[:0]
	for _, c := range in.collided {
		if _, ok := in.byHash[c.hash]; !ok {
			in.byHash[c.hash] = c.id
			continue
		}
		kept = append(kept, c)
	}
	clear(in.collided[len(kept):])
	in.collided = kept
}
